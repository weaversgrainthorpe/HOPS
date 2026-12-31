import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';

vi.mock('#lib/utils/api.ts', async (orig) => ({
  ...(await orig<typeof import('#lib/utils/api.ts')>()),
  getDashboardSettings: vi.fn(),
  listSettings: vi.fn()
}));

import * as api from '#lib/utils/api.ts';
import { HopsUnreachableError } from '#lib/utils/errors.ts';
import DashboardSettingsSection from './DashboardSettingsSection.svelte';

const effective = {
  statusChecksEnabled: true, statusCheckIntervalMinutes: 5, statusCheckTimeoutSeconds: 10, editIdleTimeoutMinutes: 15, animatedFolderBackgrounds: false
};
const setting = (key: string, min: number, max: number, dflt: string) =>
  ({ key, type: 'int', value: dflt, chosen: false, default: dflt, restartRequired: false, description: '', min, max });

beforeEach(() => {
  vi.mocked(api.getDashboardSettings).mockResolvedValue({
    overrides: { statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null, editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null },
    effective, inherited: effective, revision: 1
  } as never);
  vi.mocked(api.listSettings).mockReset();
  vi.mocked(api.listSettings).mockResolvedValue({ settings: [
    setting('status.check_interval_minutes', 1, 1440, '5'),
    setting('status.check_timeout_seconds', 1, 120, '10'),
    setting('editmode.idle_timeout_minutes', 0, 1440, '15')
  ] } as never);
});

const section = () => render(DashboardSettingsSection, { props: { dashboardId: 'd1' } });
const row = (key: string) => document.querySelector(`[data-setting="${key}"]`) as HTMLElement;
/** Ticks "Different for this dashboard" on a row, and types `text` into its box. */
async function type(key: string, text: string) {
  const tick = row(key).querySelector('.override-toggle input') as HTMLInputElement;
  if (!tick.checked) await fireEvent.click(tick);
  await fireEvent.input(document.getElementById(`amount-${key}`)!, { target: { value: text } });
  return row(key).querySelector('[role="alert"]')?.textContent?.trim();
}

describe("a dashboard's own settings", () => {
  // HOPS takes 1 to 1,440 minutes and 1 to 120 seconds: a longer one is refused here, where it is typed, not later at
  // the dashboard's Save.
  it('Check every and the wait for an answer say their whole range, and refuse an amount over it', async () => {
    section();
    await screen.findAllByText('Different for this dashboard');
    expect(await type('statusCheckIntervalMinutes', '5000')).toBe('Enter a whole number of minutes from 1 to 1,440.');
    expect(await type('statusCheckIntervalMinutes', '0')).toBe('Enter a whole number of minutes from 1 to 1,440.');
    expect(await type('statusCheckIntervalMinutes', '1440')).toBeUndefined();
    expect(await type('statusCheckTimeoutSeconds', '121')).toBe('Enter a whole number of seconds from 1 to 120.');
  });

  it('a setting that needs its global one, with HOPS out of reach: a short reason in the brackets, then what it means', async () => {
    vi.mocked(api.listSettings).mockRejectedValue(new HopsUnreachableError());
    section();
    await vi.waitFor(() => expect(row('editIdleTimeoutMinutes').querySelector('[role="alert"]')).toBeTruthy());
    const said = () => row('editIdleTimeoutMinutes').querySelector('[role="alert"]')?.textContent?.replace(/\s+/g, ' ').trim();
    expect(said()).toMatch(/^Couldn't load the global settings this one is based on \(HOPS couldn't be reached\), so it can't be changed here now\./);
    vi.mocked(api.listSettings).mockRejectedValue(new Error(''));
    await fireEvent.click(row('editIdleTimeoutMinutes').querySelector('button')!);
    await vi.waitFor(() => expect(said()).toMatch(/based on \(HOPS didn't say why\), so it can't be changed here now\./));
  });
});
