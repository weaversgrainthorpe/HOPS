import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { ZONE_MAP_FILES } from '#lib/settings/zoneMap.ts';
import { getConfigFor } from './api';
import { HOPS_UNREACHABLE } from './errors';
import { swMayCache, isCacheableApiPath, isKeptConfigRead, offlineFallbackFor, precacheList, isOnOpenOnly, shellRequest, isAppShell, SHELL_PATH, KEPT_HEADER, KEPT_WAIT_MS, networkOrKept, markKept, noteKept, isKept, keptTime, fetchAndKeep, dropKeptConfigReads, keepIconFamily, answerStatic, isUnchanging, HOPS_ANSWER_HEADER, answerNavigation, fromGatewayNotHops, installRequests } from './swCache';

const res = (ok: boolean, cc?: string) => ({ ok, headers: new Headers(cc ? { 'Cache-Control': cc } : {}) });

describe('swMayCache', () => {
  it('keeps ordinary successful responses for offline use', () => {
    expect(swMayCache(res(true))).toBe(true);
    expect(swMayCache(res(true, 'public, max-age=60'))).toBe(true);
  });
  it('never keeps no-store (admin) responses or failures', () => {
    expect(swMayCache(res(true, 'private, no-store'))).toBe(false);
    expect(swMayCache(res(false))).toBe(false);
  });
  it("never keeps a private answer (a signed-in admin's config read)", () => {
    expect(swMayCache(res(true, 'private'))).toBe(false);
    expect(swMayCache(res(true, 'Private'))).toBe(false);
  });
});

describe('dropKeptConfigReads', () => {
  it('drops every kept config read in every cache, and nothing else', async () => {
    const entries = new Map<string, string[]>([
      ['runtime', ['http://hops.test/api/config', 'http://hops.test/api/config?dashboard=a', 'http://hops.test/api/config/dashboard/a', 'http://hops.test/icons/x.svg']],
      ['other', ['http://hops.test/api/config']]
    ]);
    const store = {
      keys: async () => [...entries.keys()],
      open: async (name: string) => ({
        keys: async () => (entries.get(name) ?? []).map((u) => new Request(u)),
        delete: async (r: Request) => {
          entries.set(name, (entries.get(name) ?? []).filter((u) => u !== r.url));
          return true;
        }
      })
    } as unknown as CacheStorage;
    await dropKeptConfigReads(store);
    expect(entries.get('runtime')).toEqual(['http://hops.test/icons/x.svg']);
    expect(entries.get('other')).toEqual([]);
  });
  it('does nothing where there are no caches', async () => {
    await expect(dropKeptConfigReads(null)).resolves.toBeUndefined();
  });
});

describe('isCacheableApiPath / offlineFallbackFor', () => {
  it('keeps every config read for offline use, as /api/config was', () => {
    expect(isCacheableApiPath('/api/config')).toBe(true);
    expect(isCacheableApiPath('/api/config/dashboard/home')).toBe(true);
    expect(isCacheableApiPath('/api/auth/check')).toBe(false);
    expect(isCacheableApiPath('/api/config/import')).toBe(false);
  });
  it('keeps the built-in Font Awesome icons a page drew, so its tiles look right offline', () => {
    expect(isCacheableApiPath('/api/icons/iconify/fa6-solid.json')).toBe(true);
    expect(isCacheableApiPath('/api/icons/dashboard/proxmox.svg')).toBe(true);
  });
  it('keeps no other /api/icons/ read: HOPS serves no /api/icons/uploaded/, and the rest are admin-only answers', () => {
    expect(isCacheableApiPath('/api/icons/uploaded/x.png')).toBe(false);
    expect(isCacheableApiPath('/api/icons/usage')).toBe(false);
  });
  it('names only reads under /api/: pictures and other files are the static rules (answerStatic)', () => {
    for (const p of ['/icons/a.png', '/backgrounds/b.jpg', '/pictures/' + 'ab'.repeat(32) + '.png']) expect(isCacheableApiPath(p)).toBe(false);
  });
  it('never keeps /api/version: it is how the app learns the server is down', () => {
    expect(isCacheableApiPath('/api/version')).toBe(false);
  });
  it('an index-plus-one read with no copy falls back to the whole config; nothing else does', () => {
    expect(offlineFallbackFor(new URL('http://h/api/config?dashboard=home'))).toBe('/api/config');
    expect(offlineFallbackFor(new URL('http://h/api/config?dashboard='))).toBe('/api/config');
    expect(offlineFallbackFor(new URL('http://h/api/config'))).toBeNull();
    expect(offlineFallbackFor(new URL('http://h/api/config/dashboard/home'))).toBeNull();
  });
});

describe('precacheList', () => {
  it('keeps the build and the static files', () => {
    expect(precacheList(['/_app/a.js'], ['/favicon.svg'])).toEqual(['/_app/a.js', '/favicon.svg']);
  });
  it("leaves the party's pictures until a party starts", () => {
    expect(precacheList(['/_app/a.js'], ['/favicon.svg', '/party/disco/bunny.webp', '/party/space/hop-still.webp', '/party/underwater/backdrop.webp'])).toEqual(['/_app/a.js', '/favicon.svg']);
  });
  it("leaves the time zone map's two files until the map opens; every other part of the build is kept", () => {
    const build = [
      '/_app/immutable/entry/start.Ab1.js',
      '/_app/immutable/chunks/DbTo-YdS.js',
      '/_app/immutable/assets/zone-shapes.C3x9kQ.json',
      '/_app/immutable/assets/zone-hours.Zz-12_.json',
      '/_app/immutable/assets/0.Q1.css',
      '/_app/immutable/assets/not-zone-shapes.Q2.json',
      '/_app/immutable/nodes/zone-shapes.Q3.js'
    ];
    expect(precacheList(build, ['/favicon.svg'])).toEqual([
      '/_app/immutable/entry/start.Ab1.js',
      '/_app/immutable/chunks/DbTo-YdS.js',
      '/_app/immutable/assets/0.Q1.css',
      '/_app/immutable/assets/not-zone-shapes.Q2.json',
      '/_app/immutable/nodes/zone-shapes.Q3.js',
      '/favicon.svg'
    ]);
  });
  it("the map's files are named as precacheList expects (the loader imports them as files, ?url)", () => {
    expect(isOnOpenOnly(ZONE_MAP_FILES[0].replace(/^.*\//, '/_app/immutable/assets/').replace(/\.json.*$/, '.H4sh.json'))).toBe(true);
    expect(ZONE_MAP_FILES.map((u) => u.replace(/\?.*$/, '').replace(/^.*\//, ''))).toEqual(['zone-shapes.json', 'zone-hours.json']);
  });
});

describe('shellRequest', () => {
  it('asks for the page itself, which SvelteKit never lists', () => {
    expect(new URL(shellRequest('http://h:1/').url).pathname).toBe(SHELL_PATH);
  });
  it('takes the page from the server, never an old copy in the browser cache', () => {
    // An old page names old chunks, which this version does not keep.
    expect(shellRequest('http://h:1/').cache).toBe('reload');
  });
});

describe('installRequests', () => {
  it('takes every file whose name is not build-versioned from the server, never a copy in a browser or proxy cache', () => {
    const reqs = installRequests(['/_app/immutable/entry/app.1a2b.js', '/_app/version.json', '/favicon.svg', '/manifest.webmanifest'], 'http://h:1');
    expect(reqs.map((r) => [new URL(r.url).pathname, r.cache])).toEqual([
      ['/_app/immutable/entry/app.1a2b.js', 'default'],
      ['/_app/version.json', 'reload'],
      ['/favicon.svg', 'reload'],
      ['/manifest.webmanifest', 'reload']
    ]);
  });
});

describe('answerNavigation', () => {
  const shell = () => new Response('<html>kept shell</html>', { headers: { 'Content-Type': 'text/html' } });
  it("HOPS's page is passed on", async () => {
    const res = await answerNavigation(async () => new Response('fresh page'), async () => shell());
    expect(await res.text()).toBe('fresh page');
  });
  it("a proxy's 502/503/504 (no HOPS mark) gets the kept page, as when HOPS can't be reached", async () => {
    for (const status of [502, 503, 504]) {
      const res = await answerNavigation(async () => new Response('Bad Gateway', { status }), async () => shell());
      expect(res.status, String(status)).toBe(200);
      expect(await res.text(), String(status)).toBe('<html>kept shell</html>');
    }
  });
  it("HOPS's own 503 page (marked) is passed on, never swapped for the kept page", async () => {
    const res = await answerNavigation(
      async () => new Response('HOPS is starting', { status: 503, headers: { [HOPS_ANSWER_HEADER]: '1' } }),
      async () => shell()
    );
    expect(res.status).toBe(503);
    expect(await res.text()).toBe('HOPS is starting');
  });
  it("HOPS can't be reached: the kept page", async () => {
    const res = await answerNavigation(async () => { throw new TypeError('Failed to fetch'); }, async () => shell());
    expect(await res.text()).toBe('<html>kept shell</html>');
  });
  it("no kept page: the proxy's answer, or the offline 503 when HOPS can't be reached", async () => {
    const proxied = await answerNavigation(async () => new Response('Bad Gateway', { status: 502 }), async () => undefined);
    expect(proxied.status).toBe(502);
    expect(await proxied.text()).toBe('Bad Gateway');
    const offline = await answerNavigation(async () => { throw new TypeError('Failed to fetch'); }, async () => undefined);
    expect(offline.status).toBe(503);
    expect(await offline.text()).toBe(HOPS_UNREACHABLE);
  });
  it('a kept page that cannot be read is the same as none, with a warning', async () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => undefined);
    try {
      const res = await answerNavigation(async () => new Response('Bad Gateway', { status: 504 }), async () => { throw new Error('cache broken'); });
      expect(res.status).toBe(504);
      expect(warn).toHaveBeenCalledWith(expect.stringContaining('could not read its kept copy'), expect.any(Error));
    } finally {
      warn.mockRestore();
    }
  });
  it('fromGatewayNotHops: only an unmarked 502/503/504', () => {
    expect(fromGatewayNotHops(new Response('', { status: 502 }))).toBe(true);
    expect(fromGatewayNotHops(new Response('', { status: 503, headers: { [HOPS_ANSWER_HEADER]: '1' } }))).toBe(false);
    expect(fromGatewayNotHops(new Response('', { status: 500 }))).toBe(false);
  });
});

describe('isAppShell', () => {
  const html = (body: string, init: ResponseInit = {}) =>
    new Response(body, { headers: { 'Content-Type': 'text/html; charset=utf-8' }, ...init });
  const page = '<script src="/_app/immutable/entry/start.js"></script>';

  it('takes the real page', async () => {
    expect(await isAppShell(html(page))).toBe(true);
  });
  it("refuses a proxy's 200 sign-in page", async () => {
    expect(await isAppShell(html('<form action="/login"><input type="password"></form>'))).toBe(false);
  });
  it('refuses a failed answer, even with the right body', async () => {
    expect(await isAppShell(html(page, { status: 500 }))).toBe(false);
  });
  it('refuses something that is not a page', async () => {
    expect(await isAppShell(new Response(page, { headers: { 'Content-Type': 'application/json' } }))).toBe(false);
  });
  it('refuses a redirect to somewhere else', async () => {
    const res = html(page);
    Object.defineProperty(res, 'redirected', { value: true });
    expect(await isAppShell(res)).toBe(false);
  });
});

describe('kept answers', () => {
  it('a marked answer keeps its body, status and headers', async () => {
    const res = markKept(new Response('{"a":1}', { status: 200, headers: { 'Content-Type': 'application/json' } }));
    expect(res.headers.get(KEPT_HEADER)).toBe('1');
    expect(res.headers.get('Content-Type')).toBe('application/json');
    expect(res.status).toBe(200);
    expect(await res.json()).toEqual({ a: 1 });
  });
  it('the note sits beside the answer, never in it', () => {
    const answer = noteKept({ dashboards: [] });
    expect(isKept(answer)).toBe(true);
    expect(JSON.stringify(answer)).toBe('{"dashboards":[]}');
    expect(isKept({ dashboards: [] })).toBe(false);
    expect(isKept(null)).toBe(false);
    expect(noteKept(null)).toBeNull();
  });
  // R3: a saved copy says when it was taken (api.ts reads the kept answer's Date header into UTC with a Z).
  it('a kept answer carries the time it was taken, beside it and never in it', () => {
    const answer = noteKept({ dashboards: [] }, '2026-12-15T04:20:57.000Z');
    expect(isKept(answer)).toBe(true);
    expect(keptTime(answer)).toBe('2026-12-15T04:20:57.000Z');
    expect(JSON.stringify(answer)).toBe('{"dashboards":[]}');
  });
  it('no time given: not known, never made up', () => {
    expect(keptTime(noteKept({ a: 1 }))).toBeNull();
    expect(keptTime(noteKept({ a: 1 }, null))).toBeNull();
    expect(keptTime({ a: 1 })).toBeNull(); // not kept at all
  });
});

describe('isKeptConfigRead', () => {
  it('is the config reads, and not the kept icons', () => {
    expect(isKeptConfigRead('/api/config')).toBe(true);
    expect(isKeptConfigRead('/api/config/dashboard/home')).toBe(true);
    expect(isKeptConfigRead('/api/icons/dashboard/a.png')).toBe(false);
    expect(isKeptConfigRead('/api/config/import')).toBe(false);
  });
});

describe('networkOrKept', () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  const deferred = () => {
    let resolve!: (r: Response) => void;
    let reject!: (e: Error) => void;
    const promise = new Promise<Response>((res, rej) => {
      resolve = res;
      reject = rej;
    });
    return { promise, resolve, reject };
  };
  const kept = () => async () => new Response('kept');
  const none = async () => undefined;
  /** Whether `p` has settled yet, after the promises due have run. */
  const settled = async (p: Promise<unknown>) => {
    let done = false;
    void p.then(() => (done = true), () => (done = true));
    await vi.advanceTimersByTimeAsync(0);
    return done;
  };

  it('stays under the client limit', () => {
    expect(KEPT_WAIT_MS).toBe(45_000);
  });

  it('answers from the network, unmarked, when it lands in time', async () => {
    const net = deferred();
    const read = vi.fn(kept());
    const answer = networkOrKept(net.promise, read, KEPT_WAIT_MS);
    await vi.advanceTimersByTimeAsync(KEPT_WAIT_MS - 1);
    net.resolve(new Response('fresh'));
    const res = await answer;
    expect(await res.text()).toBe('fresh');
    expect(res.headers.get(KEPT_HEADER)).toBeNull();
    expect(read).not.toHaveBeenCalled();
  });

  it('answers from the kept copy, marked, once the limit passes, and the network goes on', async () => {
    const net = deferred();
    const answer = networkOrKept(net.promise, kept(), KEPT_WAIT_MS);
    await vi.advanceTimersByTimeAsync(KEPT_WAIT_MS - 1);
    expect(await settled(answer)).toBe(false);
    await vi.advanceTimersByTimeAsync(1);
    const res = await answer;
    expect(await res.text()).toBe('kept');
    expect(res.headers.get(KEPT_HEADER)).toBe('1');
    // The caller's own promise is untouched: it still finishes and refreshes the copy.
    net.resolve(new Response('fresh'));
    expect(await (await net.promise).text()).toBe('fresh');
  });

  it('with no kept copy it keeps waiting past the limit, and takes the late answer unmarked', async () => {
    const net = deferred();
    const answer = networkOrKept(net.promise, none, KEPT_WAIT_MS);
    await vi.advanceTimersByTimeAsync(KEPT_WAIT_MS * 10);
    expect(await settled(answer)).toBe(false);
    net.resolve(new Response('late'));
    const res = await answer;
    expect(await res.text()).toBe('late');
    expect(res.headers.get(KEPT_HEADER)).toBeNull();
  });

  it('a kept copy that cannot be read at the limit never fails early: it keeps waiting', async () => {
    const net = deferred();
    const answer = networkOrKept(net.promise, async () => { throw new Error('cache broken'); }, KEPT_WAIT_MS);
    await vi.advanceTimersByTimeAsync(KEPT_WAIT_MS + 1);
    expect(await settled(answer)).toBe(false);
    net.resolve(new Response('late'));
    expect(await (await answer).text()).toBe('late');
  });

  it('a network failure with no kept copy past the limit is the offline answer, as before', async () => {
    const net = deferred();
    const answer = networkOrKept(net.promise, none, KEPT_WAIT_MS);
    await vi.advanceTimersByTimeAsync(KEPT_WAIT_MS + 1);
    net.reject(new TypeError('failed'));
    const res = await answer;
    expect(res.status).toBe(503);
    expect(await res.text()).toBe(''); // no words: none are HOPS's
  });

  it('a network failure inside the limit answers from the kept copy at once, marked', async () => {
    const net = deferred();
    const answer = networkOrKept(net.promise, kept(), KEPT_WAIT_MS);
    net.reject(new TypeError('failed'));
    const res = await answer;
    expect(res.headers.get(KEPT_HEADER)).toBe('1');
    expect(await res.text()).toBe('kept');
  });

  it('a network failure whose kept copy cannot be read is the offline answer, never a rejection', async () => {
    const net = deferred();
    const answer = networkOrKept(net.promise, async () => { throw new Error('cache broken'); }, KEPT_WAIT_MS);
    net.reject(new TypeError('failed'));
    const res = await answer;
    expect(res.status).toBe(503);
    expect(await res.text()).toBe(''); // no words: none are HOPS's
  });

  it("with nothing kept, a dashboard that can't be read says HOPS couldn't be reached and what to do, never the bare word offline", async () => {
    const offline = await networkOrKept(Promise.reject(new TypeError('failed')), none, KEPT_WAIT_MS);
    const real = globalThis.fetch;
    globalThis.fetch = vi.fn(async () => offline) as unknown as typeof fetch;
    try {
      await expect(getConfigFor('home')).rejects.toThrow(HOPS_UNREACHABLE);
    } finally {
      globalThis.fetch = real;
    }
  });

  it('an error answer from the server is passed on, not swapped for a kept copy', async () => {
    const res = await networkOrKept(Promise.resolve(new Response('no', { status: 500 })), kept(), KEPT_WAIT_MS);
    expect(res.status).toBe(500);
  });

  // A reverse proxy in front of HOPS answers 502/503/504 itself when HOPS is down: that is "can't reach HOPS", not
  // HOPS's answer. HOPS's own answers carry HOPS_ANSWER_HEADER, so its own 503 (the start-up or unavailable page,
  // R2) is still passed on.
  it.each([502, 503, 504])("a proxy's %i (no HOPS mark) is can't-reach: the kept copy answers, marked", async (status) => {
    const res = await networkOrKept(Promise.resolve(new Response('Bad gateway', { status })), kept(), KEPT_WAIT_MS);
    expect(res.headers.get(KEPT_HEADER)).toBe('1');
    expect(await res.text()).toBe('kept');
  });

  it("a proxy's 502 with no kept copy is passed on as it came", async () => {
    const res = await networkOrKept(Promise.resolve(new Response('Bad gateway', { status: 502 })), none, KEPT_WAIT_MS);
    expect(res.status).toBe(502);
    expect(res.headers.get(KEPT_HEADER)).toBeNull();
  });

  it("a proxy's 502 whose kept copy cannot be read is passed on as it came", async () => {
    const res = await networkOrKept(
      Promise.resolve(new Response('Bad gateway', { status: 502 })),
      async () => { throw new Error('cache broken'); },
      KEPT_WAIT_MS
    );
    expect(res.status).toBe(502);
  });

  it("HOPS's own 503 (marked as HOPS's) is passed on, never swapped for a kept copy", async () => {
    const own = new Response('{"error":"unavailable"}', { status: 503, headers: { [HOPS_ANSWER_HEADER]: '1' } });
    const read = vi.fn(kept());
    const res = await networkOrKept(Promise.resolve(own), read, KEPT_WAIT_MS);
    expect(res.status).toBe(503);
    expect(res.headers.get(KEPT_HEADER)).toBeNull();
    expect(read).not.toHaveBeenCalled();
  });

  it('with no limit (kept icons) it never gives up on the network', async () => {
    const net = deferred();
    const read = vi.fn(kept());
    const answer = networkOrKept(net.promise, read, null);
    await vi.advanceTimersByTimeAsync(KEPT_WAIT_MS * 10);
    expect(await settled(answer)).toBe(false);
    expect(read).not.toHaveBeenCalled();
    net.resolve(new Response('fresh'));
    expect(await (await answer).text()).toBe('fresh');
  });
});

describe('fetchAndKeep', () => {
  const req = () => new Request('http://hops.test/api/config');
  /** A body that sends some bytes, then its connection drops. */
  const droppingBody = () =>
    new ReadableStream<Uint8Array>({
      start(c) {
        c.enqueue(new TextEncoder().encode('{"dashb'));
        c.error(new TypeError('connection dropped'));
      }
    });
  function fakeCache(opts: { putFails?: boolean } = {}) {
    const stored = new Map<string, Response>();
    return {
      stored,
      put: vi.fn(async (r: Request, res: Response) => {
        if (opts.putFails) throw new DOMException('full', 'QuotaExceededError');
        stored.set(r.url, res);
      }),
      delete: vi.fn(async (r: Request) => stored.delete(r.url))
    };
  }

  it('keeps the whole answer and hands the app the same body', async () => {
    const cache = fakeCache();
    const res = await fetchAndKeep(req(), async () => new Response('{"ok":1}', { headers: { 'Content-Type': 'application/json' } }), async () => cache);
    expect(await res.text()).toBe('{"ok":1}');
    expect(res.headers.get('Content-Type')).toBe('application/json');
    expect(await cache.stored.get('http://hops.test/api/config')!.text()).toBe('{"ok":1}');
  });

  it('a body that fails partway is a failed read: nothing kept, and networkOrKept answers from the kept copy, marked', async () => {
    const cache = fakeCache();
    const network = fetchAndKeep(req(), async () => new Response(droppingBody()), async () => cache);
    await expect(network).rejects.toThrow();
    expect(cache.put).not.toHaveBeenCalled();
    const res = await networkOrKept(fetchAndKeep(req(), async () => new Response(droppingBody()), async () => cache), async () => new Response('kept'), KEPT_WAIT_MS);
    expect(res.headers.get(KEPT_HEADER)).toBe('1');
    expect(await res.text()).toBe('kept');
  });

  it('a copy that cannot be kept drops the older one, and the app still gets its answer', async () => {
    const cache = fakeCache({ putFails: true });
    cache.stored.set('http://hops.test/api/config', new Response('older'));
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
    const res = await fetchAndKeep(req(), async () => new Response('fresh'), async () => cache);
    expect(await res.text()).toBe('fresh');
    // A later outage must not show a copy older than the one last seen.
    expect(cache.stored.has('http://hops.test/api/config')).toBe(false);
    warn.mockRestore();
  });

  it('a no-store answer is never kept, and drops any copy kept earlier', async () => {
    const cache = fakeCache();
    cache.stored.set('http://hops.test/api/config', new Response('older'));
    const res = await fetchAndKeep(req(), async () => new Response('admin', { headers: { 'Cache-Control': 'no-store' } }), async () => cache);
    expect(await res.text()).toBe('admin');
    expect(cache.put).not.toHaveBeenCalled();
    expect(cache.stored.size).toBe(0);
  });

  it("a private answer (a signed-in admin's config) is never kept, and drops any copy kept earlier", async () => {
    const cache = fakeCache();
    cache.stored.set('http://hops.test/api/config', new Response('older'));
    const res = await fetchAndKeep(req(), async () => new Response('admin', { headers: { 'Cache-Control': 'private' } }), async () => cache);
    expect(await res.text()).toBe('admin');
    expect(cache.put).not.toHaveBeenCalled();
    expect(cache.stored.size).toBe(0);
  });

  // Task 93: a dashboard HOPS no longer sends this browser (deleted, or now Admin only) never comes back offline.
  function listingCache() {
    const c = fakeCache();
    return Object.assign(c, {
      keys: vi.fn(async () => [...c.stored.keys()].map((u) => new Request(u))),
      match: vi.fn(async (r: Request) => c.stored.get(r.url)?.clone())
    });
  }
  const json = (o: unknown) => new Response(JSON.stringify(o), { headers: { 'Content-Type': 'application/json' } });

  it('a 404 for a kept one-dashboard read drops its copy', async () => {
    const cache = fakeCache();
    const r = new Request('http://hops.test/api/config/dashboard/lab');
    cache.stored.set(r.url, new Response('{"dashboard":{"id":"lab"}}'));
    const res = await fetchAndKeep(r, async () => new Response('{"error":"Dashboard not found"}', { status: 404 }), async () => cache);
    expect(res.status).toBe(404);
    expect(cache.stored.has(r.url)).toBe(false);
  });

  it('a fresh config answer drops the kept copies of dashboards it no longer lists, and keeps the rest', async () => {
    const cache = listingCache();
    cache.stored.set('http://hops.test/api/config/dashboard/lab', json({ dashboard: { id: 'lab' } }));
    cache.stored.set('http://hops.test/api/config/dashboard/home', json({ dashboard: { id: 'home' } }));
    cache.stored.set('http://hops.test/api/config?dashboard=lab', json({ dashboards: [{ id: 'home' }, { id: 'lab' }] }));
    cache.stored.set('http://hops.test/api/config?dashboard=home', json({ dashboards: [{ id: 'home' }] }));
    cache.stored.set('http://hops.test/icons/a.png', new Response('png'));
    await fetchAndKeep(req(), async () => json({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ id: 'home' }] }), async () => cache);
    expect([...cache.stored.keys()].sort()).toEqual([
      'http://hops.test/api/config',
      'http://hops.test/api/config/dashboard/home',
      'http://hops.test/api/config?dashboard=home',
      'http://hops.test/icons/a.png'
    ]);
  });

  it('a failed server answer is passed on and keeps nothing', async () => {
    const cache = fakeCache();
    const res = await fetchAndKeep(req(), async () => new Response('no', { status: 500 }), async () => cache);
    expect(res.status).toBe(500);
    expect(cache.put).not.toHaveBeenCalled();
    expect(cache.delete).not.toHaveBeenCalled();
  });
});

// Task 115: a kept built-in icon keeps its light and dark versions beside it, for offline switching.
describe('keepIconFamily', () => {
  const D = 'http://hops.example.lan/api/icons/dashboard/';
  function fakeCache(kept: string[] = []) {
    const store = new Map<string, Response>(kept.map((u) => [u, new Response('x')]));
    return {
      store,
      cache: {
        put: async (r: Request, res: Response) => void store.set(r.url, res),
        delete: async (r: Request) => store.delete(r.url),
        match: async (r: Request) => store.get(r.url)
      }
    };
  }
  const svg = () => new Response('<svg/>', { status: 200, headers: { 'Content-Type': 'image/svg+xml' } });

  it('fetches and keeps the other version not kept yet', async () => {
    const { store, cache } = fakeCache();
    const fetched: string[] = [];
    await keepIconFamily(new URL(`${D}github.svg?v=1`), async (r) => (fetched.push(r.url), svg()), async () => cache);
    expect(fetched).toEqual([`${D}github-light.svg?v=1`]);
    expect([...store.keys()]).toEqual([`${D}github-light.svg?v=1`]);
  });
  it('leaves one already kept, an icon with no versions, and a failure is not thrown', async () => {
    const { cache } = fakeCache([`${D}github-light.svg?v=1`]);
    const fetched: string[] = [];
    const f = async (r: Request) => (fetched.push(r.url), svg());
    await keepIconFamily(new URL(`${D}github.svg?v=1`), f, async () => cache);
    await keepIconFamily(new URL(`${D}hops.svg?v=1`), f, async () => cache);
    expect(fetched).toEqual([]);
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
    await expect(keepIconFamily(new URL(`${D}pigallery2.svg`), async () => { throw new Error('offline'); }, async () => cache)).resolves.toBeUndefined();
    expect(warn).toHaveBeenCalled();
    warn.mockRestore();
  });
});

// Phase 3.11 b1: what the service worker does with a same-origin file outside /api/ (not a page). Only an
// address whose bytes can never change is answered from the kept copy first; every other one asks HOPS first,
// so a kept copy never stands in for HOPS's own answer (R3).
describe('answerStatic', () => {
  const O = 'http://hops.example.lan';
  const PICTURE = `${O}/pictures/${'ab'.repeat(32)}.png`;
  function keptCache(kept: Record<string, string> = {}) {
    const stored = new Map<string, Response>(Object.entries(kept).map(([u, b]) => [u, new Response(b)]));
    return {
      stored,
      put: vi.fn(async (r: Request, res: Response) => void stored.set(r.url, res)),
      delete: vi.fn(async (r: Request) => stored.delete(r.url)),
      match: vi.fn(async (r: Request) => stored.get(r.url)?.clone())
    };
  }
  const answer = (
    cache: ReturnType<typeof keptCache>,
    url: string,
    fetcher: (r: Request) => Promise<Response>,
    precache: ReturnType<typeof keptCache> = keptCache()
  ) => {
    const req = new Request(url);
    return answerStatic(req, fetcher, async () => cache, () => cache.match(req), () => precache.match(req));
  };

  it('names as unchanging only a picture by its fingerprint and the build-versioned files', () => {
    expect(isUnchanging(new URL(PICTURE).pathname)).toBe(true);
    expect(isUnchanging('/_app/immutable/chunks/app.1a2b3c.js')).toBe(true);
    for (const p of ['/pictures/abc.png', '/pictures/' + 'AB'.repeat(32) + '.png', '/pictures/' + 'ab'.repeat(32), '/presets/aurora.jpg',
      '/icons/a.png', '/backgrounds/b.jpg', '/favicon.png', '/manifest.webmanifest', '/_app/version.json']) {
      expect(isUnchanging(p), p).toBe(false);
    }
  });

  it('a picture by its fingerprint is answered from the kept copy without asking HOPS', async () => {
    const cache = keptCache({ [PICTURE]: 'kept png' });
    const fetcher = vi.fn(async () => new Response('server png'));
    const res = await answer(cache, PICTURE, fetcher);
    expect(await res.text()).toBe('kept png');
    expect(fetcher).not.toHaveBeenCalled();
  });

  it('a picture by its fingerprint not kept yet is read from HOPS and kept', async () => {
    const cache = keptCache();
    const res = await answer(cache, PICTURE, async () => new Response('server png'));
    expect(await res.text()).toBe('server png');
    expect(await cache.stored.get(PICTURE)!.text()).toBe('server png');
  });

  it("any other file is HOPS's answer even when a copy is kept, and the copy is refreshed", async () => {
    for (const path of ['/presets/aurora.jpg', '/favicon.png', '/pictures/abc.png', '/_app/version.json']) {
      const url = O + path;
      const cache = keptCache({ [url]: 'old' });
      const res = await answer(cache, url, async () => new Response('new'));
      expect(await res.text(), path).toBe('new');
      expect(res.headers.get(KEPT_HEADER), path).toBeNull();
      expect(await cache.stored.get(url)!.text(), path).toBe('new');
    }
  });

  it('when HOPS cannot be reached, any other file falls back to its kept copy; with none, the offline answer', async () => {
    const url = `${O}/presets/aurora.jpg`;
    const offline = async () => { throw new TypeError('Failed to fetch'); };
    const res = await answer(keptCache({ [url]: 'kept' }), url, offline);
    expect(await res.text()).toBe('kept');
    const none = await answer(keptCache(), url, offline);
    expect(none.status).toBe(503);
  });

  it('the offline fallback for any other file is marked as a kept copy', async () => {
    const url = `${O}/presets/aurora.jpg`;
    const res = await answer(keptCache({ [url]: 'kept' }), url, async () => { throw new TypeError('Failed to fetch'); });
    expect(res.headers.get(KEPT_HEADER)).toBe('1');
  });

  it('a picture by its fingerprint whose kept copy cannot be read is asked of HOPS, with a warning', async () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => undefined);
    try {
      const req = new Request(PICTURE);
      const cache = keptCache();
      const fetcher = vi.fn(async () => new Response('server png'));
      const res = await answerStatic(req, fetcher, async () => cache, async () => { throw new Error('cache broken'); });
      expect(await res.text()).toBe('server png');
      expect(fetcher).toHaveBeenCalledTimes(1);
      expect(warn).toHaveBeenCalledWith(expect.stringContaining('could not read its kept copy'), expect.any(Error));
    } finally {
      warn.mockRestore();
    }
  });

  // This build's own files, kept at install in the cache named after the build (precacheList: the logo, favicons,
  // manifest), can't change until a new build, which starts a new cache: answered from it without asking HOPS.
  it("a file in this build's install-time cache is answered from it without asking HOPS", async () => {
    const url = `${O}/favicon-32.png`;
    const fetcher = vi.fn(async () => new Response('server'));
    const res = await answer(keptCache(), url, fetcher, keptCache({ [url]: 'installed' }));
    expect(await res.text()).toBe('installed');
    expect(res.headers.get(KEPT_HEADER)).toBeNull();
    expect(fetcher).not.toHaveBeenCalled();
  });

  it("a file not in this build's install-time cache still asks HOPS first", async () => {
    const url = `${O}/presets/aurora.jpg`;
    const fetcher = vi.fn(async () => new Response('new'));
    const res = await answer(keptCache({ [url]: 'old' }), url, fetcher, keptCache({ [`${O}/favicon.png`]: 'x' }));
    expect(await res.text()).toBe('new');
    expect(fetcher).toHaveBeenCalledTimes(1);
  });

  it("an install-time cache that cannot be read is no reason to fail: HOPS is asked, with a warning", async () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => undefined);
    try {
      const req = new Request(`${O}/favicon.png`);
      const cache = keptCache();
      const res = await answerStatic(req, async () => new Response('server'), async () => cache, () => cache.match(req),
        async () => { throw new Error('cache broken'); });
      expect(await res.text()).toBe('server');
      expect(warn).toHaveBeenCalledWith(expect.stringContaining('could not read its kept copy'), expect.any(Error));
    } finally {
      warn.mockRestore();
    }
  });

  // A slow link (a Pi Zero, a busy server): a file asked of HOPS first waits KEPT_WAIT_MS, as the config reads do, then
  // its kept copy answers, marked, when there is one; with none it keeps waiting for HOPS.
  it('a slow read of any other file gets its kept copy, marked, after the same wait as the config reads', async () => {
    vi.useFakeTimers();
    try {
      const url = `${O}/presets/aurora.jpg`;
      const never = () => new Promise<Response>(() => {});
      const res = answer(keptCache({ [url]: 'kept' }), url, never);
      await vi.advanceTimersByTimeAsync(KEPT_WAIT_MS);
      const got = await res;
      expect(await got.text()).toBe('kept');
      expect(got.headers.get(KEPT_HEADER)).toBe('1');
    } finally {
      vi.useRealTimers();
    }
  });

  it("HOPS's 404 for any other file is passed on and drops its kept copy", async () => {
    const url = `${O}/presets/gone.jpg`;
    const cache = keptCache({ [url]: 'old' });
    const res = await answer(cache, url, async () => new Response('not found', { status: 404 }));
    expect(res.status).toBe(404);
    expect(cache.stored.has(url)).toBe(false);
  });

  it('a no-store or private answer is passed on, never kept, and drops the copy kept earlier', async () => {
    for (const cc of ['no-store', 'private']) {
      const url = `${O}/favicon.png`;
      const cache = keptCache({ [url]: 'old' });
      const res = await answer(cache, url, async () => new Response('fresh', { headers: { 'Cache-Control': cc } }));
      expect(await res.text(), cc).toBe('fresh');
      expect(cache.put, cc).not.toHaveBeenCalled();
      expect(cache.stored.has(url), cc).toBe(false);
    }
  });
});
