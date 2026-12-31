import { familyUrlsOf } from '#lib/icons/iconVariant.ts';
import { HOPS_UNREACHABLE } from '#lib/utils/errors.ts';

/**
 * Whether the service worker may keep a copy of this API response for offline use. A response
 * the server marks `no-store` (e.g. GET /api/config carrying admin-only backup notices) or
 * `private` (every config read a signed-in admin gets: it holds what the signed-out view leaves
 * out) is never stored, so admin content can't be served from the cache later, to anyone.
 */
export function swMayCache(res: Pick<Response, 'ok' | 'headers'>): boolean {
  return res.ok && !/\b(no-store|private)\b/i.test(res.headers.get('Cache-Control') ?? '');
}

/**
 * Drop every kept config read from this browser's caches (on signing out: a copy kept by an older
 * HOPS, before admin answers were refused, must not be served to whoever uses the browser next).
 */
export async function dropKeptConfigReads(store: CacheStorage | null = globalThis.caches ?? null): Promise<void> {
  if (!store) return;
  for (const name of await store.keys()) {
    const cache = await store.open(name);
    for (const req of await cache.keys()) {
      if (isKeptConfigRead(new URL(req.url).pathname)) await cache.delete(req);
    }
  }
}

/**
 * Whether this browser keeps a copy of the dashboards: the whole config, which answers for every dashboard's page
 * (offlineFallbackFor). One that can't be read is the same as none.
 */
export async function dashboardsKept(store: CacheStorage | null = globalThis.caches ?? null): Promise<boolean> {
  try {
    return !!(await store?.match('/api/config'));
  } catch (e) {
    console.warn('HOPS could not look for its offline copy of the dashboards', e);
    return false;
  }
}

/**
 * The API reads the service worker keeps (network first, the cached copy offline) so a dashboard
 * still renders offline. The config reads are kept per address: the whole config, the
 * index-plus-one form (`/api/config?dashboard=…`) and the one-dashboard read
 * (`/api/config/dashboard/…`). `/api/version` is left out on purpose: it is how the app learns the
 * server is down, and a kept copy would answer "up" and hide the offline banner.
 */
export function isCacheableApiPath(pathname: string): boolean {
  return (
    pathname === '/api/config' ||
    pathname.startsWith('/api/config/dashboard/') ||
    pathname.startsWith('/api/icons/dashboard/') ||
    pathname.startsWith('/api/icons/iconify/')
  );
}

/**
 * A picture of yours, named by its fingerprint (`/pictures/<sha256>.<ext>`, design §4.6): a replaced picture has a
 * new address, so the bytes at this one never change.
 */
const FINGERPRINTED_PICTURE = /^\/pictures\/[0-9a-f]{64}\.[a-z0-9]+$/;

/** SvelteKit's build files, named after their contents by each build. */
const BUILD_VERSIONED = '/_app/immutable/';

/** Whether the bytes at this address can never change, so a kept copy may answer before HOPS is asked. */
export function isUnchanging(pathname: string): boolean {
  return FINGERPRINTED_PICTURE.test(pathname) || pathname.startsWith(BUILD_VERSIONED);
}

/**
 * The service worker's answer for a same-origin file outside /api/ (not a page). A file this build kept at install
 * (`precached`: the cache named after the build, precacheList: the logo, favicons, manifest) can't change until a new
 * build, which starts a new cache, so that copy answers without asking HOPS. One whose bytes can never change
 * (isUnchanging) is answered from its kept copy when there is one. Every other one (the built-in backgrounds, the
 * party's pictures, any file not kept at install) asks HOPS first, as the config reads do (fetchAndKeep,
 * networkOrKept): HOPS's answer is what the page gets, a 404 drops the kept copy, a no-store or private answer is never
 * kept, and the kept copy (marked, as every kept answer is) is used only when HOPS can't be reached or is still
 * answering after KEPT_WAIT_MS (R3).
 */
export async function answerStatic(
  request: Request,
  fetcher: (request: Request) => Promise<Response>,
  openCache: () => Promise<KeepCache>,
  keptCopy: () => Promise<Response | undefined>,
  precached: () => Promise<Response | undefined> = async () => undefined
): Promise<Response> {
  const installed = await readKept(precached);
  if (installed) return installed;
  if (isUnchanging(new URL(request.url).pathname)) {
    const kept = await readKept(keptCopy);
    if (kept) return kept;
  }
  return networkOrKept(fetchAndKeep(request, fetcher, openCache), keptCopy, KEPT_WAIT_MS);
}

/** A kept copy, or undefined when there is none or it can't be read (then HOPS is asked, with a warning). */
async function readKept(read: () => Promise<Response | undefined>): Promise<Response | undefined> {
  try {
    return await read();
  } catch (e) {
    console.warn('HOPS could not read its kept copy of a file; it asks HOPS for it instead', e);
    return undefined;
  }
}

/** The kept reads that hold the dashboards, as opposed to the kept icons and backgrounds. */
export function isKeptConfigRead(pathname: string): boolean {
  return pathname === '/api/config' || pathname.startsWith('/api/config/dashboard/');
}

/**
 * How long a config read waits for the server before a kept copy answers instead. Below the app's
 * own 60 s limits (WHOLE_LOAD_TIMEOUT_MS, LIGHT_READ_TIMEOUT_MS), so on a slow link the kept copy
 * gets to answer before the read is given up as failed.
 */
export const KEPT_WAIT_MS = 45_000;

/**
 * Offline, with no copy of this exact read: another kept answer that serves it. The index-plus-one
 * read falls back to the whole config (every dashboard in full is a valid answer to it), so a page
 * kept before partial loading existed still opens offline. Null: no fallback.
 */
export function offlineFallbackFor(url: URL): string | null {
  return url.pathname === '/api/config' && url.searchParams.has('dashboard') ? '/api/config' : null;
}

/** The address of the app's one HTML page: every path the server doesn't know serves the same page. */
export const SHELL_PATH = '/';

/**
 * Static files kept only once used, never at install: the party's pictures (about 0.5 MB a theme, the
 * logo-triple-click easter egg) load when a party starts, only its theme's, so nobody pays for them up front.
 */
export const ON_DEMAND_PREFIX = '/party/';

/**
 * Built files kept only once used, never at install: the time zone map's two files (its zone areas, about
 * 295 KB with the land it draws, and its zones' hours), which only Settings › Global settings › Time zone
 * draws. They are built as files named after their source (lib/settings/zoneMap.ts imports them with ?url),
 * so they are known by name.
 */
const ON_OPEN_ONLY = /\/_app\/immutable\/assets\/zone-(shapes|hours)\.[^/.]+\.json$/;

/** Whether a built file is one the service worker leaves until it is used (ON_OPEN_ONLY). */
export function isOnOpenOnly(path: string): boolean {
  return ON_OPEN_ONLY.test(path);
}

/** What the service worker keeps at install, beside the page itself (see shellRequest). */
export function precacheList(build: string[], files: string[]): string[] {
  return [...build.filter((f) => !isOnOpenOnly(f)), ...files.filter((f) => !f.startsWith(ON_DEMAND_PREFIX))];
}

/**
 * SvelteKit's `build` and `files` lists never name the fallback page (index.html); without it no
 * offline navigation has a page to show. The page is always taken from the server (`reload`): a
 * copy from the browser's own cache could be the previous version, naming chunks this version
 * doesn't keep.
 */
export function shellRequest(origin: string): Request {
  return new Request(new URL(SHELL_PATH, origin), { cache: 'reload' });
}

/**
 * The install-time requests for precacheList's files. A file whose name is build-versioned (isUnchanging: the bytes at
 * its name never change) may come from the browser's cache. Every other one (the logo, favicons, manifest, version
 * file) is taken from the server (`reload`), as the page is (shellRequest): a copy a browser or proxy cache still holds
 * could be an older one, kept for good in this build's cache.
 */
export function installRequests(files: string[], origin: string): Request[] {
  return files.map((f) => new Request(new URL(f, origin), isUnchanging(f) ? {} : { cache: 'reload' }));
}

/**
 * Whether `res` really is HOPS's page. A proxy in front can answer 200 with its own sign-in page,
 * which must never be kept and shown as the app during an outage.
 */
export async function isAppShell(res: Response): Promise<boolean> {
  if (!res.ok || res.redirected || !/html/i.test(res.headers.get('Content-Type') ?? '')) return false;
  return (await res.text()).includes('/_app/immutable/');
}

/**
 * Set by HOPS on every answer it gives (the server's middleware). A 502, 503 or 504 without it came from something in
 * front of HOPS (a reverse proxy whose HOPS is down): that is "can't reach HOPS", not HOPS's answer.
 */
export const HOPS_ANSWER_HEADER = 'X-HOPS';

/** Whether `res` is a gateway's "the server behind me is down", not an answer from HOPS (HOPS_ANSWER_HEADER). */
export function fromGatewayNotHops(res: Response): boolean {
  return (res.status === 502 || res.status === 503 || res.status === 504) && !res.headers.get(HOPS_ANSWER_HEADER);
}

/**
 * The service worker's answer to a page load (a navigation). HOPS's answer is passed on, its own 503 page (start-up,
 * unavailable) included. When HOPS can't be reached, or a proxy in front says it is down (fromGatewayNotHops), the
 * page kept at install (`shell`, SHELL_PATH) answers, so a deep link still opens and the app shows its own offline
 * banner and saved copy. It is not marked (KEPT_HEADER): a page can't read its own load's headers, and the app learns
 * it is offline from its own reads. With no kept page: the proxy's answer, or a 503 that says so when HOPS can't be
 * reached. A kept page that can't be read is the same as none (with a warning).
 */
export async function answerNavigation(
  fetcher: () => Promise<Response>,
  shell: () => Promise<Response | undefined>
): Promise<Response> {
  let answer: Response;
  try {
    answer = await fetcher();
  } catch {
    return (await readKept(shell)) ?? new Response(HOPS_UNREACHABLE, { status: 503, headers: { 'Content-Type': 'text/plain; charset=utf-8' } });
  }
  if (!fromGatewayNotHops(answer)) return answer;
  return (await readKept(shell)) ?? answer;
}

/** Set by the service worker on an answer it gave from a kept copy, not from the server. */
export const KEPT_HEADER = 'X-HOPS-Kept-Copy';

/** A kept answer, marked so the app knows it isn't the server's. */
export function markKept(res: Response): Response {
  const headers = new Headers(res.headers);
  headers.set(KEPT_HEADER, '1');
  return new Response(res.body, { status: res.status, statusText: res.statusText, headers });
}

/**
 * The answer to a kept read. The server's if it lands first. A failed read gets the kept copy,
 * marked, at once. A read still running after `waitMs` (null: no limit) gets the kept copy, marked,
 * while `network` carries on: the caller's promise still finishes and refreshes the copy. With no
 * copy to give it keeps waiting, so a slow read never fails earlier than it would have without the
 * limit. Nothing kept and nothing from the server: a 503 with no words (they would be taken as HOPS's own), so the
 * app says that HOPS couldn't be reached and what to do.
 */
export async function networkOrKept(
  network: Promise<Response>,
  keptCopy: () => Promise<Response | undefined>,
  waitMs: number | null
): Promise<Response> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  const slow = new Promise<null>((resolve) => {
    if (waitMs !== null) timer = setTimeout(() => resolve(null), waitMs);
  });
  try {
    const first = await Promise.race([network, slow]);
    if (first && fromGatewayNotHops(first)) {
      // A proxy says HOPS is down: the kept copy, marked, as when HOPS can't be reached; with none, the proxy's answer.
      const kept = await readKept(keptCopy);
      return kept ? markKept(kept) : first;
    }
    if (first) return first;
    // The server may still answer: a copy that can't be read is no reason to stop waiting for it.
    const kept = await keptCopy().catch(() => undefined); // nsf: allow A kept copy that can't be read is the same as none.
    return kept ? markKept(kept) : await network;
  } catch {
    // A copy that can't be read is the same as none: the app's offline answer, never a rejection.
    const kept = await keptCopy().catch(() => undefined); // nsf: allow A kept copy that can't be read is the same as none.
    if (kept) return markKept(kept);
    return new Response(null, { status: 503 });
  } finally {
    clearTimeout(timer);
  }
}

/** The part of a Cache that fetchAndKeep uses (keys and match: to drop copies of dashboards gone since). */
export interface KeepCache {
  put(request: Request, response: Response): Promise<void>;
  delete(request: Request): Promise<boolean>;
  keys?(): Promise<readonly Request[]>;
  match?(request: Request): Promise<Response | undefined>;
}

/** The dashboard ids a config answer (whole, or index plus one) lists. Null: not readable as one. */
function dashboardIdsIn(json: unknown): Set<string> | null {
  const list = (json as { dashboards?: unknown } | null)?.dashboards;
  if (!Array.isArray(list)) return null;
  return new Set(list.map((d) => (d as { id?: unknown } | null)?.id).filter((id): id is string => typeof id === 'string'));
}

/**
 * A fresh config answer lists every dashboard this browser may still see: a kept copy of any other one
 * (deleted, or now Admin only, which HOPS no longer sends to this viewer, Task 93) is dropped, so an outage
 * can never show it again. That is a kept one-dashboard read of an id not listed, and a kept whole or
 * index-plus-one read that holds one. A copy that can't be read is dropped too.
 */
export async function dropGoneDashboardCopies(cache: KeepCache, fresh: Set<string>, except: string): Promise<void> {
  if (!cache.keys || !cache.match) return;
  for (const req of await cache.keys()) {
    if (req.url === except) continue;
    const path = new URL(req.url).pathname;
    if (path.startsWith('/api/config/dashboard/')) {
      const id = decodeURIComponent(path.slice('/api/config/dashboard/'.length));
      if (!fresh.has(id)) await cache.delete(req);
    } else if (path === '/api/config') {
      const kept = await cache.match(req);
      if (!kept) continue;
      let ids: Set<string> | null;
      try {
        ids = dashboardIdsIn(await kept.json());
      } catch {
        ids = null; // a kept copy that can't be read is stale: deleted just below
      }
      if (ids === null || [...ids].some((id) => !fresh.has(id))) await cache.delete(req);
    }
  }
}

/**
 * Read from the server and keep the answer. Resolves only once the whole body has arrived: a body
 * that stalls halfway counts as not answered yet, and one whose connection drops partway rejects,
 * so networkOrKept answers from the kept copy rather than handing the app a body that then fails.
 * A copy that can't be kept drops the older one, so a later outage can never show a copy older
 * than the last one seen; the app still gets its answer. A no-store or private answer (a
 * signed-in admin's) is never kept and drops any copy kept earlier, and so does a 404.
 * A fresh config answer also drops the kept copies of dashboards it no longer lists (dropGoneDashboardCopies).
 */
export async function fetchAndKeep(
  request: Request,
  fetcher: (request: Request) => Promise<Response>,
  openCache: () => Promise<KeepCache>
): Promise<Response> {
  const fresh = await fetcher(request);
  if (swMayCache(fresh)) {
    const body = await fresh.arrayBuffer();
    const answer = () => new Response(body, { status: fresh.status, statusText: fresh.statusText, headers: fresh.headers });
    try {
      const cache = await openCache();
      await cache.put(request, answer());
      if (new URL(request.url).pathname === '/api/config') {
        let ids: Set<string> | null = null;
        try {
          ids = dashboardIdsIn(JSON.parse(new TextDecoder().decode(body)));
        } catch {
          ids = null; // not a config answer HOPS would send: nothing to compare with
        }
        if (ids) {
          try {
            await dropGoneDashboardCopies(cache, ids, request.url);
          } catch (e) {
            console.warn('HOPS could not drop offline copies of dashboards no longer shown here', e);
          }
        }
      }
    } catch (e) {
      console.warn('HOPS could not keep an offline copy; the older one is dropped', e);
      try {
        await (await openCache()).delete(request);
      } catch (e2) {
        console.warn('HOPS could not drop the older offline copy', e2);
      }
    }
    return answer();
  }
  // A no-store answer, or a read HOPS says isn't there (404: a dashboard deleted, or Admin only to this viewer; a
  // file gone): the copy kept earlier goes.
  if (fresh.ok || fresh.status === 404) {
    try {
      await (await openCache()).delete(request);
    } catch (e) {
      console.warn('HOPS could not drop an offline copy', e);
    }
  }
  return fresh;
}

// The answers that came from a kept copy, each with the moment it was taken (UTC with a Z; null: not known). Beside
// the data, not in it: a config can be saved back or exported, and the mark must never go with it.
const keptAnswers = new WeakMap<object, string | null>();

/**
 * Note `answer` as read from a kept copy, taken at `at` (UTC with a Z: the kept answer's own Date header, the moment
 * HOPS made it on HOPS's clock, tenet 13; api.ts reads it with momentStamp). Left out or null: the moment isn't
 * known, and none is made up. Returns the answer.
 */
export function noteKept<T>(answer: T, at: string | null = null): T {
  if (typeof answer === 'object' && answer !== null) keptAnswers.set(answer, at);
  return answer;
}

export function isKept(answer: unknown): boolean {
  return typeof answer === 'object' && answer !== null && keptAnswers.has(answer);
}

/** When a kept answer was taken (UTC with a Z), or null: not a kept answer, or its time isn't known. */
export function keptTime(answer: unknown): string | null {
  return (typeof answer === 'object' && answer !== null && keptAnswers.get(answer)) || null;
}

/**
 * A built-in icon was just kept: keep the other versions it may be drawn as (its light and dark
 * versions, Task 115) too, so switching the theme or a tile's colour offline still shows a picture.
 * Only the ones not kept yet are fetched; a failure is only a warning (the app then shows the chosen
 * icon itself, packagedIcon.showChosenIcon).
 */
export async function keepIconFamily(
  url: URL,
  fetcher: (request: Request) => Promise<Response>,
  openCache: () => Promise<KeepCache>
): Promise<void> {
  for (const other of familyUrlsOf(url.pathname + url.search)) {
    const request = new Request(new URL(other, url.origin));
    try {
      const cache = await openCache();
      if (cache.match && (await cache.match(request))) continue;
      await fetchAndKeep(request, fetcher, openCache);
    } catch (e) {
      console.warn('HOPS could not keep the other version of a built-in icon for offline use', e);
    }
  }
}
