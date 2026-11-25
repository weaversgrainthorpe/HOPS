// The no-silent-failure rule: "can't reach the backend" (offline) and "reached it, but it
// answered with an error or no version" (degraded, shown as status 'error') are different states.
import { describe, it, expect, vi, beforeEach } from 'vitest';
import { get } from 'svelte/store';

const getBackendVersion = vi.fn();
vi.mock('$lib/utils/api', async () => ({
  HttpStatusError: (await vi.importActual<typeof import('$lib/utils/api')>('$lib/utils/api')).HttpStatusError,
  ProbeTimeoutError: (await vi.importActual<typeof import('$lib/utils/api')>('$lib/utils/api')).ProbeTimeoutError,
  getBackendVersion: () => getBackendVersion()
}));

import { backendStatus } from './backendStatus';
import { HttpStatusError, ProbeTimeoutError } from '$lib/utils/api';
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

  it('an answer without a version is degraded, not "online, version unknown"', async () => {
    getBackendVersion.mockResolvedValue({});
    await backendStatus.check();
    expect(get(backendStatus).status).toBe('error');
  });
});
