import { get, writable } from 'svelte/store';
import { dev } from '$app/env';
import type { Config } from '#lib/types/index.ts';
import { getConfig } from '#lib/utils/api.ts';
import { logError } from '#lib/utils/errors.ts';
import { dashboardsKept } from '#lib/utils/swCache.ts';
import { config, configError, WHOLE_LOAD_TIMEOUT_MS } from './config';
import { toast } from './toast';

// Whether this browser holds a copy of HOPS to open while the server is down. Registered here, not
// by SvelteKit, because its own registration only logs a failure to the console: a copy that could
// not be stored must be said, and it decides whether the page opens at all during an outage.

/**
 * 'ready': the dashboards are kept too, not only HOPS's own files (confirmKept); signed in, that the worker runs.
 * 'signed-in': HOPS answers this browser as the admin, whose dashboards are never kept, though this tab may not know
 *   it (signed in in another one).
 * 'needs-https': browsers run a service worker only on https:// or localhost.
 * 'unavailable': this browser can't, or it is blocked here; nothing went wrong.
 * 'update-failed': a newer copy couldn't be saved; the previous one is still kept and works.
 */
export type OfflineCopyState = 'checking' | 'ready' | 'signed-in' | 'needs-https' | 'unavailable' | 'failed' | 'update-failed';

export const offlineCopy = writable<OfflineCopyState>('checking');

/** About HOPS's Offline copy line: what the copy is for and its state, in normal body text. */
export interface OfflineCopyLine {
  /** The sentence after "Offline copy:" ("ready. If the HOPS server is down, …"). */
  text: string;
  /** 'error' for a copy that couldn't be saved or updated: the error colour and an icon, never calm grey. */
  tone: 'normal' | 'error';
  /** Where to read how to fix it (a new tab). */
  link?: { href: string; label: string };
}

/** Where the deployment guide explains opening HOPS with https:// (USER_GUIDE's offline-copy section points there too). */
export const HTTPS_GUIDE_URL = 'https://github.com/weaversgrainthorpe/HOPS/blob/main/DEPLOY-DETAILS.md#https';

/**
 * What About HOPS says about the offline copy. A signed-in admin's browser keeps no copy of the
 * dashboards (every config read it gets is private, and a kept one is dropped), so "ready" would
 * claim a copy that isn't there: while signed in it says the copy is off. Problems are still said
 * as they are, since they hold for this browser's signed-out viewers too.
 */
export function offlineCopyLine(state: OfflineCopyState, signedIn: boolean): OfflineCopyLine {
  if (signedIn && state === 'ready') return { text: OFFLINE_COPY_OFF_SIGNED_IN, tone: 'normal' };
  return OFFLINE_COPY_LINES[state];
}

export const OFFLINE_COPY_OFF_SIGNED_IN =
  "off while you're signed in, so this browser keeps no copy of private settings.";

const OFFLINE_COPY_LINES: Record<OfflineCopyState, OfflineCopyLine> = {
  checking: { text: 'being set up in this browser…', tone: 'normal' },
  ready: { text: 'ready. If the HOPS server is down, this browser can still open your dashboards.', tone: 'normal' },
  'signed-in': { text: OFFLINE_COPY_OFF_SIGNED_IN, tone: 'normal' },
  'needs-https': {
    text: 'off. Browsers only keep an offline copy of a site opened with https://, and this HOPS is opened with http://.',
    tone: 'normal',
    link: { href: HTTPS_GUIDE_URL, label: 'How to open HOPS with https:// →' }
  },
  unavailable: {
    text: "not available in this browser (for example in a private window, or where site data is blocked), so if the HOPS server is down, this browser can't open your dashboards.",
    tone: 'normal'
  },
  failed: {
    text: "couldn't be saved, so if the HOPS server is down, this browser may not open your dashboards. Reload the page to try again.",
    tone: 'error'
  },
  'update-failed': {
    text: "couldn't be updated. The previous copy is still kept, so if the HOPS server is down, this browser opens your dashboards as they were then. Reload the page to try again.",
    tone: 'error'
  }
};

export const OFFLINE_COPY_FAILED =
  "HOPS couldn't save its offline copy, so this browser may not open it while the server is down.";

export const OFFLINE_COPY_UPDATE_FAILED =
  "HOPS couldn't update its offline copy; the previous version is still kept.";

function failed(): void {
  offlineCopy.set('failed');
  toast.error(OFFLINE_COPY_FAILED);
}

/** Ends the running confirmKept, if any. */
let stopConfirming = () => {};

/**
 * A worker is active: "ready" is said only once it keeps the dashboards. The page reads them before its first worker
 * runs, and a new build's worker drops the copies of the one before (its activate step), so with none kept the page
 * reads them once more, now through the worker. It follows the page's dashboards: none held yet, there is nothing to
 * say until their load fails; an admin's answers are never kept, so signing out looks again.
 */
function confirmKept(): void {
  stopConfirming();
  let live = true;
  let asked = false;
  const say = (state: OfflineCopyState) => {
    if (live) offlineCopy.set(state);
  };
  const look = async () => {
    if (await dashboardsKept()) return say('ready');
    if (!live) return;
    // Ready before and no copy any more (storage full, or signed in in another tab): one more read tells which.
    if (asked && get(offlineCopy) !== 'ready') return;
    asked = true;
    say('checking');
    let read: Config;
    try {
      read = await getConfig({ timeoutMs: WHOLE_LOAD_TIMEOUT_MS });
    } catch (e) {
      // No toast: the page says itself that HOPS can't be reached or isn't available. About HOPS says this.
      logError('Reading the dashboards for the offline copy', e);
      return say('failed');
    }
    if (!read.signedOutView) {
      asked = false;
      return say('signed-in');
    }
    if (await dashboardsKept()) say('ready');
    else if (live) failed();
  };
  say('checking');
  // With none held: on its way while they load, and not once that has failed (no toast: the page says why itself).
  const noneHeld = () => say(get(configError) === null ? 'checking' : 'failed');
  const unsubscribe = [
    config.subscribe((held) => {
      if (held?.signedOutView) return void look();
      asked = false;
      if (held) say('signed-in');
      else noneHeld();
    }),
    configError.subscribe(() => {
      if (!get(config)) noneHeld();
    })
  ];
  stopConfirming = () => {
    live = false;
    for (const stop of unsubscribe) stop();
  };
}

function follow(registration: ServiceWorkerRegistration): void {
  const seen = new WeakSet<ServiceWorker>();
  const watch = (worker: ServiceWorker | null) => {
    if (!worker || seen.has(worker)) return;
    seen.add(worker);
    worker.addEventListener('statechange', () => {
      if (worker.state === 'activated') confirmKept();
      // An install that fails ends here. Replaced by a newer one, that one is now installing.
      // With an older copy still active, only the update failed: that copy still opens.
      else if (worker.state === 'redundant' && !registration.installing && !registration.waiting) {
        if (registration.active) {
          stopConfirming();
          offlineCopy.set('update-failed');
          toast.error(OFFLINE_COPY_UPDATE_FAILED);
        } else failed();
      }
    });
  };
  const pending = registration.installing ?? registration.waiting;
  if (pending) watch(pending);
  else if (registration.active) confirmKept();
  registration.addEventListener('updatefound', () => watch(registration.installing));
}

export async function startOfflineCopy(): Promise<void> {
  stopConfirming();
  if (dev) {
    offlineCopy.set('unavailable');
    return;
  }
  if (!('serviceWorker' in navigator)) {
    offlineCopy.set(window.isSecureContext ? 'unavailable' : 'needs-https');
    return;
  }
  try {
    // A module: the form SvelteKit builds it in.
    const registration = await navigator.serviceWorker.register('/service-worker.js', { type: 'module' });
    if (registration) follow(registration);
    else offlineCopy.set('unavailable');
  } catch (e) {
    // A browser that blocks service workers here (a private window, site data blocked) refuses with
    // a SecurityError: nothing went wrong, so no toast; About still says it isn't available.
    if (e instanceof DOMException && e.name === 'SecurityError') offlineCopy.set('unavailable');
    else failed();
  }
}
