import { writable, derived } from 'svelte/store';
import { getBackendVersion, HttpStatusError, ProbeTimeoutError } from '#lib/utils/api.ts';
import { HopsUnreachableError, isBackendDownStatus } from '#lib/utils/errors.ts';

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
 * Whether a failed probe or request means the server can't be reached: it got no answer (api.ts says so with a
 * HopsUnreachableError; the probe's own fetch rejects with a TypeError), or a
 * proxy in front answers 502/503/504 (the backend behind it is down). Any other error means the
 * backend answered, with an error (degraded). The two are shown differently.
 */
export function isServerDown(e: unknown): boolean {
  return e instanceof HopsUnreachableError || e instanceof TypeError || (e instanceof HttpStatusError && isBackendDownStatus(e.status));
}

/**
 * The dot's words when HOPS answers but can't read its database (Task 162, M2). The page can't know what HOPS runs on,
 * so they have the line to type for each system; the server's own words (backup_notices.go, restartByHandOn) have its one.
 */
export const DATABASE_UNREADABLE =
  "HOPS is running but can't read its database, so dashboards may not load and changes may not save. Press Retry in a minute; if this keeps happening, restart HOPS on the computer it runs on. " +
  'If it was installed as a service: on Linux, type sudo systemctl restart hops in a terminal. ' +
  'On Windows, open PowerShell as administrator (click Start, type powershell, click "Run as administrator" on the right, then click Yes), and type Restart-Service HOPSServer. ' +
  "On a Mac, open Terminal (press Cmd+Space, type terminal and press Return), and type sudo launchctl kickstart -k system/lan.hops.server; if it asks for a password, type your Mac's: nothing shows as you type it.";

/**
 * When the dot says the database can't be read (Task 162 fix round, M2): a read that ran out of time
 * mostly means HOPS's one database connection is busy (a backup, a save), so it takes three such
 * answers in a row; a read that really failed takes two in a row. Any mix of three failed reads in a
 * row counts too. One good read clears both.
 */
export const DB_FAILS_BEFORE_AMBER = 2;
export const DB_BUSY_FAILS_BEFORE_AMBER = 3;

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
  /** Failed database reads in a row: any kind, and those that weren't timeouts. */
  let dbFailStreak = 0;
  let dbErrorStreak = 0;

  async function check() {
    const startTime = performance.now();

    try {
      const result = await getBackendVersion();
      const endTime = performance.now();
      // Reached, but no version in the answer: degraded, never "online, version unknown".
      const version = result && typeof result.version === 'string' && result.version ? result.version : null;
      // Running, but its database can't be read: degraded, never green "online" while every action fails.
      // A busy connection (a timeout) is not that until it lasts (see DB_BUSY_FAILS_BEFORE_AMBER).
      if (result?.database?.connected === false) {
        dbFailStreak++;
        dbErrorStreak = result.database.busy === true ? 0 : dbErrorStreak + 1;
      } else {
        dbFailStreak = 0;
        dbErrorStreak = 0;
      }
      const dbDown = dbErrorStreak >= DB_FAILS_BEFORE_AMBER || dbFailStreak >= DB_BUSY_FAILS_BEFORE_AMBER;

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
    reset: () => { stopPolling(); dbFailStreak = 0; dbErrorStreak = 0; set(initialState); }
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
