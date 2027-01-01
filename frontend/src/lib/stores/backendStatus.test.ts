// The no-silent-failure rule: "can't reach the backend" (offline) and "reached it, but it
// answered with an error or no version" (degraded, shown as status 'error') are different states.
import { describe, it, expect, vi, beforeEach } from 'vitest';
import { get } from 'svelte/store';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

const getBackendVersion = vi.fn();
vi.mock('#lib/utils/api.ts', async () => ({
  HttpStatusError: (await vi.importActual<typeof import('#lib/utils/api.ts')>('#lib/utils/api.ts')).HttpStatusError,
  ProbeTimeoutError: (await vi.importActual<typeof import('#lib/utils/api.ts')>('#lib/utils/api.ts')).ProbeTimeoutError,
  getBackendVersion: () => getBackendVersion()
}));

import { backendStatus } from './backendStatus';
import { HttpStatusError, ProbeTimeoutError } from '#lib/utils/api.ts';
import { isBackendOffline, DATABASE_UNREADABLE } from './backendStatus';

beforeEach(() => {
  backendStatus.reset();
  getBackendVersion.mockReset();
});

describe('backend status', () => {
  it('a version answer is online', async () => {
    getBackendVersion.mockResolvedValue({ version: '3.0.0' });
    await backendStatus.check();
    expect(get(backendStatus).status).toBe('online');
    expect(get(backendStatus).version).toBe('3.0.0');
  });

  it('a network failure (fetch rejects with a TypeError) is offline', async () => {
    getBackendVersion.mockRejectedValue(new TypeError('Failed to fetch'));
    await backendStatus.check();
    expect(get(backendStatus).status).toBe('offline');
  });

  it('an HTTP error answer is degraded (status error), not offline', async () => {
    getBackendVersion.mockRejectedValue(new Error('Server error (500)'));
    await backendStatus.check();
    expect(get(backendStatus).status).toBe('error');
  });

  for (const status of [502, 503, 504]) {
    it(`a proxy ${status} (the backend behind it is down) is offline, not degraded`, async () => {
      getBackendVersion.mockRejectedValue(new HttpStatusError(`The server answered ${status}`, status));
      await backendStatus.check();
      expect(get(backendStatus).status).toBe('offline');
    });
  }

  it('a probe with no reply in time is its own state (slow): not offline, not degraded, and it does not count as the server being down', async () => {
    getBackendVersion.mockRejectedValue(new ProbeTimeoutError());
    await backendStatus.check();
    expect(get(backendStatus).status).toBe('slow');
    expect(get(isBackendOffline), 'the settings are not greyed out as if it were down').toBe(false);
    getBackendVersion.mockResolvedValue({ version: '3.0.0' });
    await backendStatus.check();
    expect(get(backendStatus).status).toBe('online');
  });

  it('a 500 from the backend itself stays degraded', async () => {
    getBackendVersion.mockRejectedValue(new HttpStatusError('The server answered 500', 500));
    await backendStatus.check();
    expect(get(backendStatus).status).toBe('error');
  });

  it('Task 162 M2: running but unable to read its database (two reads in a row) is degraded with its reason, never online', async () => {
    getBackendVersion.mockResolvedValue({ version: '3.2.0', database: { connected: false } });
    await backendStatus.check();
    expect(get(backendStatus).status, 'one failed read is not yet the alarm').toBe('online');
    await backendStatus.check();
    expect(get(backendStatus).status).toBe('error');
    expect(get(backendStatus).problem).toBe(DATABASE_UNREADABLE);
    getBackendVersion.mockResolvedValue({ version: '3.2.0', database: { connected: true } });
    await backendStatus.check();
    expect(get(backendStatus).status).toBe('online');
    expect(get(backendStatus).problem).toBeNull();
  });

  it('M2 fix round: a busy database (reads that ran out of time) turns amber only on the third in a row', async () => {
    getBackendVersion.mockResolvedValue({ version: '3.2.0', database: { connected: false, busy: true } });
    await backendStatus.check();
    await backendStatus.check();
    expect(get(backendStatus).status).toBe('online');
    await backendStatus.check();
    expect(get(backendStatus).status).toBe('error');
    expect(get(backendStatus).problem).toBe(DATABASE_UNREADABLE);
  });

  it('M2 fix round: a good read in between starts the count again; a busy read breaks a run of real failures', async () => {
    const down = { version: '3.2.0', database: { connected: false } };
    const busy = { version: '3.2.0', database: { connected: false, busy: true } };
    const ok = { version: '3.2.0', database: { connected: true } };
    for (const answer of [down, ok, down, busy]) {
      getBackendVersion.mockResolvedValueOnce(answer);
      await backendStatus.check();
      expect(get(backendStatus).status).toBe('online');
    }
    getBackendVersion.mockResolvedValueOnce(down); // three failed reads in a row (down, busy, down)
    await backendStatus.check();
    expect(get(backendStatus).status).toBe('error');
  });

  it('Task 9.34, A34-4: the checks go on when the page was asked to leave and stayed ("Leave site?" › Stay)', async () => {
    vi.useFakeTimers();
    try {
      getBackendVersion.mockResolvedValue({ version: '3.2.0' });
      backendStatus.startPolling(30000);
      await vi.advanceTimersByTimeAsync(0);
      expect(get(backendStatus).status).toBe('online');
      window.dispatchEvent(new Event('beforeunload', { cancelable: true }));
      getBackendVersion.mockRejectedValue(new TypeError('Failed to fetch'));
      await vi.advanceTimersByTimeAsync(30000);
      expect(get(backendStatus).status, 'the dot never keeps an old "Connected to HOPS"').toBe('offline');
    } finally {
      backendStatus.stopPolling();
      vi.useRealTimers();
    }
  });

  it('an answer without a version is degraded, not "online, version unknown"', async () => {
    getBackendVersion.mockResolvedValue({});
    await backendStatus.check();
    expect(get(backendStatus).status).toBe('error');
  });
});

// The page can't know what HOPS runs on, so the words name all 3; the server's own (backup_notices.go, restartByHandOn)
// name one. Both have the same lines, which for Windows and a Mac are DEPLOY-DETAILS.md's.
describe("the dot's words when HOPS can't read its database", () => {
  it('say how to restart HOPS on Linux, Windows and a Mac', () => {
    expect(DATABASE_UNREADABLE).toBe(
      "HOPS is running but can't read its database, so dashboards may not load and changes may not save. Click Retry in a minute; if this keeps happening, restart HOPS on the computer it runs on. " +
        'If it was installed as a service: on Linux, type sudo systemctl restart hops in a terminal. ' +
        'On Windows, open PowerShell as administrator (click Start, type powershell, click "Run as administrator" on the right, then click Yes), and type Restart-Service HOPSServer. ' +
        "On a Mac, open Terminal (press Cmd+Space, type terminal and press Return), and type sudo launchctl kickstart -k system/lan.hops.server; if it asks for a password, type your Mac's: nothing shows as you type it."
    );
  });

  it('are in step with the server\'s, and with the guide', () => {
    const read = (path: string) => readFileSync(resolve(process.cwd(), '..', path), 'utf8');
    const server = read('backend/internal/api/backup_notices.go');
    const guide = read('DEPLOY-DETAILS.md').split('\n## Running as a system service\n')[1].split('\n## ')[0].split('\n');
    for (const line of ['sudo systemctl restart hops', 'Restart-Service HOPSServer', 'sudo launchctl kickstart -k system/lan.hops.server']) {
      expect(DATABASE_UNREADABLE).toContain(line);
      expect(server).toContain(line);
      if (!line.includes('systemctl')) expect(guide).toContain(line);
    }
  });
});
