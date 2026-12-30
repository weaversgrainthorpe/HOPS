import { describe, it, expect, beforeEach, vi } from 'vitest';
import { get } from 'svelte/store';

vi.mock('#lib/utils/api.ts', async () => {
  const actual = await vi.importActual<typeof import('#lib/utils/api.ts')>('#lib/utils/api.ts');
  return { MigrationFailedError: actual.MigrationFailedError, getDashboardSettings: vi.fn(), listSettings: vi.fn() };
});
vi.mock('#lib/utils/errors.ts', async (orig) => ({ ...(await orig<typeof import('#lib/utils/errors.ts')>()), logError: vi.fn() }));

import { getDashboardSettings, listSettings, MigrationFailedError, type DashboardSettingsResponse } from '#lib/utils/api.ts';
import { statusBaseFor, freshStatusBaseFor, settledStatusBase, refreshStatusBase, refreshAllStatusBases, resetStatusBaseCache } from './statusCheckBase';

const resp = (override: boolean | null) =>
  ({
    overrides: { statusChecksEnabled: override },
    effective: { statusChecksEnabled: override !== false },
    revision: 1
  }) as unknown as DashboardSettingsResponse;
const globalIs = (v: string) =>
  vi.mocked(listSettings).mockResolvedValue({ settings: [{ key: 'status.checks_enabled', value: v }] } as never);

const flush = () => new Promise((r) => setTimeout(r, 0));

beforeEach(() => {
  vi.mocked(getDashboardSettings).mockReset();
  vi.mocked(listSettings).mockReset();
  globalIs('true');
  resetStatusBaseCache();
});

describe('statusCheckBase', () => {
  it('a refresh waits for a read already in flight, then reads again (the fresher answer wins)', async () => {
    let first!: (r: DashboardSettingsResponse) => void;
    vi.mocked(getDashboardSettings)
      .mockReturnValueOnce(new Promise((r) => (first = r)))
      .mockResolvedValueOnce(resp(null));
    const s = statusBaseFor('d1');
    const done = refreshStatusBase('d1');
    expect(getDashboardSettings).toHaveBeenCalledTimes(1);
    first(resp(false)); // the stale, pre-save answer
    await done;
    expect(getDashboardSettings).toHaveBeenCalledTimes(2);
    expect(get(s)).toEqual({ state: 'ok', base: { dashboardId: 'd1', global: true, dashboard: true } });
  });

  it('refreshAllStatusBases re-reads every cached dashboard (after a global Settings save)', async () => {
    vi.mocked(getDashboardSettings).mockResolvedValue(resp(null));
    globalIs('false');
    const a = statusBaseFor('a');
    const b = statusBaseFor('b');
    await flush();
    expect(get(a)).toMatchObject({ state: 'ok', base: { global: false } });
    globalIs('true');
    await refreshAllStatusBases();
    expect(get(a)).toMatchObject({ state: 'ok', base: { global: true, dashboard: true } });
    expect(get(b)).toMatchObject({ state: 'ok', base: { global: true } });
    expect(getDashboardSettings).toHaveBeenCalledTimes(4);
  });

  it('a failure held from before is fetched again by the Status menu and the toast that asks (never said as current)', async () => {
    vi.mocked(getDashboardSettings).mockRejectedValueOnce(new Error('offline')).mockResolvedValue(resp(null));
    const s = statusBaseFor('d1');
    await flush();
    expect(get(s)).toEqual({ state: 'error', message: 'offline' });
    // The plain read keeps what it holds (a dialog showing the error with Retry)…
    statusBaseFor('d1');
    expect(getDashboardSettings).toHaveBeenCalledTimes(1);
    // …but the Status menu and its toast fetch again.
    freshStatusBaseFor('d1');
    expect(get(s)).toEqual({ state: 'loading' });
    await flush();
    expect(get(s)).toMatchObject({ state: 'ok', base: { global: true } });
    expect(getDashboardSettings).toHaveBeenCalledTimes(2);
    vi.mocked(getDashboardSettings).mockClear();
    vi.mocked(getDashboardSettings).mockRejectedValueOnce(new Error('offline'));
    await refreshStatusBase('d1');
    expect(get(s)).toEqual({ state: 'error', message: 'offline' });
    vi.mocked(getDashboardSettings).mockResolvedValue(resp(null));
    expect(await settledStatusBase('d1', 1000)).toMatchObject({ state: 'ok' });
  });

  it('a failed read is an error state, never a value', async () => {
    vi.mocked(getDashboardSettings).mockRejectedValue(new Error('boom'));
    const s = statusBaseFor('d1');
    await flush();
    expect(get(s)).toEqual({ state: 'error', message: 'boom' });
  });

  it("dashboards HOPS couldn't update are said in the error's own plain words (Task 9.34, A34-11)", async () => {
    vi.mocked(getDashboardSettings).mockRejectedValue(new MigrationFailedError('upgrade'));
    const s = statusBaseFor('d1');
    await flush();
    expect(get(s)).toEqual({ state: 'error', message: "HOPS couldn't update your saved dashboards to this version" });
  });

  it('a dashboard stored as false is Disabled; a missing global setting is an error, not a guess', async () => {
    vi.mocked(getDashboardSettings).mockResolvedValue(resp(false));
    const s = statusBaseFor('d1');
    await flush();
    expect(get(s)).toEqual({ state: 'ok', base: { dashboardId: 'd1', global: true, dashboard: false } });
    vi.mocked(listSettings).mockResolvedValue({ settings: [] } as never);
    await refreshStatusBase('d1');
    expect(get(s)).toMatchObject({ state: 'error' });
  });
});
