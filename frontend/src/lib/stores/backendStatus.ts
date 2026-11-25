import { writable, derived } from 'svelte/store';
import { getBackendVersion, HttpStatusError, ProbeTimeoutError } from '$lib/utils/api';
import { isBackendDownStatus } from '$lib/utils/errors';

// 'offline': can't reach it. 'error': reached it, it answered with an error. 'slow': reached or not, no reply in
// time. Three different things, each shown as its own state.
export type BackendStatusType = 'checking' | 'online' | 'offline' | 'error' | 'slow';

interface BackendState {
  status: BackendStatusType;
  /** With 'error': what is wrong, when the answer said (null: the general "answered with an error"). */
  problem: string | null;
  version: string | null;
  responseTime: number | null;
  lastCheck: Date | null;
}

/**
 * Whether a failed probe means the server can't be reached: fetch rejects with a TypeError, or a
 * proxy in front answers 502/503/504 (the backend behind it is down). Any other error means the
 * backend answered, with an error (degraded). The two are shown differently.
 */
export function isServerDown(e: unknown): boolean {
  return e instanceof TypeError || (e instanceof HttpStatusError && isBackendDownStatus(e.status));
}

/** The dot's words when HOPS answers but can't read its database (Task 162, M2). */
export const DATABASE_UNREADABLE =
  "HOPS is running but can't read its database, so dashboards may not load and changes may not save. Press Retry in a minute; if this keeps happening, restart HOPS on the computer it runs on (if it was installed as a service: sudo systemctl restart hops).";

const initialState: BackendState = {
  status: 'checking',
  problem: null,
  version: null,
  responseTime: null,
  lastCheck: null
};

function createBackendStatusStore() {
  const { subscribe, set, update } = writable<BackendState>(initialState);
  let intervalId: ReturnType<typeof setInterval> | undefined;

  async function check() {
    const startTime = performance.now();

    try {
      const result = await getBackendVersion();
      const endTime = performance.now();
      // Reached, but no version in the answer: degraded, never "online, version unknown".
      const version = result && typeof result.version === 'string' && result.version ? result.version : null;
      // Running, but its database can't be read: degraded, never green "online" while every action fails.
      const dbDown = result?.database?.connected === false;

      update(state => ({
        ...state,
        status: version && !dbDown ? 'online' : 'error',
        problem: dbDown ? DATABASE_UNREADABLE : null,
        version,
        responseTime: Math.round(endTime - startTime),
        lastCheck: new Date()
      }));
    } catch (e) {
      update(state => ({
        ...state,
        status: e instanceof ProbeTimeoutError ? 'slow' : isServerDown(e) ? 'offline' : 'error',
        problem: null,
        version: null,
        responseTime: null,
        lastCheck: new Date()
      }));
    }
  }

  function startPolling(intervalMs = 30000) {
    check(); // Check immediately
    if (intervalId) {
      clearInterval(intervalId);
    }
    intervalId = setInterval(check, intervalMs);
  }

  function stopPolling() {
    if (intervalId) {
      clearInterval(intervalId);
      intervalId = undefined;
    }
  }

  // Auto-cleanup if the page is unloaded (safety net for missed stopPolling calls)
  if (typeof window !== 'undefined') {
    window.addEventListener('beforeunload', stopPolling);
  }

  return {
    subscribe,
    check,
    startPolling,
    stopPolling,
    reset: () => { stopPolling(); set(initialState); }
  };
}

export const backendStatus = createBackendStatusStore();

// Derived stores for convenience
// Unusable for actions that need the backend: unreachable (offline) or answering with errors
// (degraded). Both were "offline" before the two were told apart; the guards keep that behaviour.
// Not answering in time ('slow') is shown, but it does not grey the settings out as if the server were down.
export const isBackendOffline = derived(
  backendStatus,
  $status => $status.status === 'offline' || $status.status === 'error'
);
