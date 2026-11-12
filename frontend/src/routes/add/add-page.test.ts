import { describe, it, expect, beforeEach, vi } from 'vitest';
import { render, screen, waitFor } from '@testing-library/svelte';

// Add to HOPS writes a whole dashboard from the store: it must never save from the signed-out view
// (loaded before signing in, without some tile settings), and a refusal to get past it is shown.

vi.mock('$app/stores', async () => {
  const { writable } = await import('svelte/store');
  return {
    page: writable({ url: new URL('http://localhost/add?url=https%3A%2F%2Fexample.lan%2F&title=Example'), params: {}, route: { id: '/add' } }),
    navigating: writable(null),
    updated: writable(false)
  };
});
vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), afterNavigate: () => {}, beforeNavigate: () => {} }));
vi.mock('$lib/utils/api', async () => ({
  ...(await vi.importActual<object>('$lib/utils/api')),
  getConfig: vi.fn(),
  saveDashboardV3: vi.fn(),
  getPackagedIcons: vi.fn(async () => ({ dashboardNames: [] }))
}));

import * as api from '$lib/utils/api';
import { config, resetPartialLoadingForTests, configError, STILL_SIGNED_OUT_VIEW } from '$lib/stores/config';
import { isAuthenticated, authChecked, mustChangePassword } from '$lib/stores/auth';
import { LAYOUT_VERSION } from '$lib/layout/geometry';
import type { Config } from '$lib/types';
import AddPage from './+page.svelte';

const dash = () => ({ id: 'a', name: 'Home', path: '/home', revision: 3, tabs: [{ id: 't', name: 'Main', root: { columns: 48, children: [] } }] });
const whole = (): Config => ({ schemaVersion: 3, layoutVersion: LAYOUT_VERSION, dashboards: [dash()] }) as unknown as Config;
const signedOut = (): Config => ({ ...whole(), signedOutView: true });

beforeEach(() => {
  vi.mocked(api.getConfig).mockReset();
  vi.mocked(api.saveDashboardV3).mockReset();
  resetPartialLoadingForTests();
  configError.set(null);
  mustChangePassword.set(false);
  config.set(null);
  isAuthenticated.set(true);
  authChecked.set(true);
});

describe('Add to HOPS and the signed-out view', () => {
  it('reloads a signed-out config before showing the form', async () => {
    config.set(signedOut());
    vi.mocked(api.getConfig).mockResolvedValue(whole());
    render(AddPage);
    expect(await screen.findByRole('form', { name: 'Add to HOPS' })).toBeTruthy();
    expect(api.getConfig).toHaveBeenCalledTimes(1);
  });

  it('shows the refusal, with Retry, when HOPS still sends the signed-out view, and offers no form', async () => {
    config.set(signedOut());
    vi.mocked(api.getConfig).mockResolvedValue(signedOut());
    render(AddPage);
    await waitFor(() => expect(screen.getByRole('alert').textContent).toContain(STILL_SIGNED_OUT_VIEW));
    expect(screen.getByRole('button', { name: 'Retry' })).toBeTruthy();
    expect(screen.queryByRole('form', { name: 'Add to HOPS' })).toBeNull();
    // Not reloaded in a loop: once, until Retry.
    await new Promise((r) => setTimeout(r, 20));
    expect(api.getConfig).toHaveBeenCalledTimes(1);
    expect(api.saveDashboardV3).not.toHaveBeenCalled();
  });
});
