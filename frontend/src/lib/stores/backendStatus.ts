import { writable, derived } from 'svelte/store';
import { getBackendVersion, HttpStatusError, ProbeTimeoutError } from '$lib/utils/api';
import { isBackendDownStatus } from '$lib/utils/errors';

// 'offline': can't reach it. 'error': reached it, it answered with an error. 'slow': reached or not, no reply in
// time. Three different things, each shown as its own state.
export type BackendStatusType = 'checking' | 'online' | 'offline' | 'error' | 'slow';

interface BackendState {
  status: BackendStatusType;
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

const initialState: BackendState = {
  status: 'checking',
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

      update(state => ({
        ...state,
        status: version ? 'online' : 'error',
        version,
        responseTime: Math.round(endTime - startTime),
        lastCheck: new Date()
      }));
    } catch (e) {
      update(state => ({
        ...state,
        status: e instanceof ProbeTimeoutError ? 'slow' : isServerDown(e) ? 'offline' : 'error',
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
export const isBackendOnline = derived(
  backendStatus,
  $status => $status.status === 'online'
);

// Unusable for actions that need the backend: unreachable (offline) or answering with errors
// (degraded). Both were "offline" before the two were told apart; the guards keep that behaviour.
// Not answering in time ('slow') is shown, but it does not grey the settings out as if the server were down.
export const isBackendOffline = derived(
  backendStatus,
  $status => $status.status === 'offline' || $status.status === 'error'
);

export const isBackendChecking = derived(
  backendStatus,
  $status => $status.status === 'checking'
);
