import { self as sw } from '$app/service-worker';
import { version } from '$app/env';
import { assets, immutable } from '$app/manifest';
import { asset, resolve } from '$app/paths';
import { isCacheableApiPath, isKeptConfigRead, offlineFallbackFor, networkOrKept, fetchAndKeep, precacheList, installRequests, shellRequest, isAppShell, KEPT_WAIT_MS, SHELL_PATH, keepIconFamily, answerStatic, answerNavigation } from '#lib/utils/swCache.ts';
import { DASHBOARD_ICON_PREFIX } from '#lib/utils/iconSuggest.ts';

// HOPS PWA service worker.
//
// What we keep, and when a kept copy answers:
//   - The page itself (the SPA shell), the SvelteKit build and the files in /static, at install, in a cache
//     named after this build (precacheList: a few large files only once they are used). A new build starts
//     new caches and deletes the old ones. A file in that cache answers from it without asking HOPS: it
//     can't change until a new build.
//   - Files whose bytes can never change (isUnchanging): your pictures, named by their fingerprint
//     (/pictures/<sha256>.<ext>), and SvelteKit's build-versioned files (/_app/immutable/). The kept copy
//     answers first; HOPS is asked only when there is none.
//   - Every other same-origin file (the built-in backgrounds under /presets/, the party's pictures, any
//     file not kept at install): HOPS is asked first, every time (answerStatic). Its answer is what the
//     page gets; a 404 drops the kept copy; a no-store or private answer is never kept. The kept copy
//     answers only when HOPS can't be reached (or a proxy in front says it is down: a 502/503/504 without
//     HOPS's own mark), or is still answering after KEPT_WAIT_MS, marked as every kept answer is (the page
//     looks at the mark only on the dashboard data, below: a kept picture or file is no reason for the
//     "saved copy" banner).
//   - /api/config, its ?dashboard= form and /api/config/dashboard/… — the dashboard data — and the
//     built-in icons (/api/icons/dashboard/, /api/icons/iconify/): HOPS first, the kept copy when it
//     can't be reached. When offline, the last-seen dashboard layout still renders (an index-plus-one read with no copy falls
//     back to the whole config's copy). A kept answer is marked (KEPT_HEADER), so the app can say what
//     it is showing and read again once the server answers. A proxy's 502/503/504 (no HOPS mark) counts as
//     can't reach; HOPS's own 503 (its start-up or unavailable page) is passed on. On a slow link the same marked copy answers
//     a config read still running after KEPT_WAIT_MS, before the app's own limit gives the read up; the
//     read carries on and refreshes the copy. With no copy it just keeps waiting.
//
// What we don't keep:
//   - Auth calls (/api/auth/*) — stale auth is worse than no auth.
//   - /api/version — the app's reachability probe. A kept copy would say the
//     server is up when it isn't, and old data would show with no banner.
//   - Status checks (/api/status/* and the batch /api/status?id=…) — would freeze indicators at last
//     known state, which the UI already does through its probe of the server
//     (stores/network.ts), so the SW staying out of the way is right.
//   - Every other /api/ read, and anything mutating (POST/PUT/DELETE) — let those
//     fail loudly when offline so the user knows the change didn't go through.
//
// Navigation (HTML) requests get the SPA shell when offline, or when a proxy in front answers 502/503/504 without
// HOPS's mark, so deep links like /my-dashboard still work — client-side routing takes over once the shell loads.
// HOPS's own 503 page is passed on.

// The build's own files and those in /static, each as its address in HOPS ("/_app/…", "/favicon.svg").
const build = immutable.map((f) => resolve(f.path));
const files = assets.map((f) => asset(f.path));

const PRECACHE = `hops-precache-${version}`;
const RUNTIME = `hops-runtime-${version}`;

/** The kept answer to this read: its own copy, or another that serves it (offlineFallbackFor). */
async function keptCopyOf(request: Request, url: URL): Promise<Response | undefined> {
  const cached = await caches.match(request);
  if (cached) return cached;
  const fallback = offlineFallbackFor(url);
  return fallback ? caches.match(fallback) : undefined;
}

sw.addEventListener('install', (event) => {
  event.waitUntil(
    (async () => {
      // Checked first, so a proxy's sign-in page keeps nothing at all. A failed install is shown by
      // the page (lib/stores/offlineCopy.ts).
      const shell = await fetch(shellRequest(sw.location.origin));
      if (!(await isAppShell(shell.clone()))) throw new Error("The server's answer is not the HOPS page");
      const cache = await caches.open(PRECACHE);
      await cache.addAll(installRequests(precacheList(build, files), sw.location.origin));
      await cache.put(shellRequest(sw.location.origin), shell);
    })(),
  );
  sw.skipWaiting();
});

sw.addEventListener('activate', (event) => {
  event.waitUntil(
    (async () => {
      const keys = await caches.keys();
      await Promise.all(
        keys.map((key) => {
          if (key !== PRECACHE && key !== RUNTIME) return caches.delete(key);
          return undefined;
        }),
      );
      await sw.clients.claim();
    })(),
  );
});

sw.addEventListener('fetch', (event) => {
  const { request } = event;
  if (request.method !== 'GET') return;

  const url = new URL(request.url);
  if (url.origin !== sw.location.origin) return;

  // 1) Navigation requests — HOPS first; the SPA shell when HOPS can't be reached or a proxy says it is down
  //    (answerNavigation).
  if (request.mode === 'navigate') {
    event.respondWith(answerNavigation(() => fetch(request), async () => (await caches.open(PRECACHE)).match(SHELL_PATH)));
    return;
  }

  // 2) API — selective. Most paths are network-only. The cacheable few use
  //    network-first with cached fallback so the dashboard renders offline.
  if (url.pathname.startsWith('/api/')) {
    if (!isCacheableApiPath(url.pathname)) return;

    const network = fetchAndKeep(request, (r) => fetch(r), () => caches.open(RUNTIME));
    // Answered from a kept copy, the worker must still live to see this read refresh it.
    event.waitUntil(network.then(async (res) => {
      // A built-in icon: its light and dark versions are kept beside it (Task 115).
      if (res.ok && url.pathname.startsWith(DASHBOARD_ICON_PREFIX)) await keepIconFamily(url, (r) => fetch(r), () => caches.open(RUNTIME));
    }, () => undefined));
    event.respondWith(networkOrKept(network, () => keptCopyOf(request, url), isKeptConfigRead(url.pathname) ? KEPT_WAIT_MS : null));
    return;
  }

  // 3) Other files — this build's install-time copy first, then the kept copy for bytes that never change; otherwise
  //    HOPS first (answerStatic).
  event.respondWith(answerStatic(request, (r) => fetch(r), () => caches.open(RUNTIME), () => caches.match(request),
    async () => (await caches.open(PRECACHE)).match(request)));
});
