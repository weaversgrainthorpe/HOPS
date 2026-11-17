import { describe, it, expect, beforeEach, vi } from 'vitest';
import { render, screen, waitFor, fireEvent } from '@testing-library/svelte';

// Task 49 (X1): "Copy the details" (after a hand-off got no answer) uses the shared copyText, one wording.
const copyText = vi.hoisted(() => vi.fn(async (_t: string) => {}));
vi.mock('$lib/utils/clipboard', async () => ({ ...(await vi.importActual<object>('$lib/utils/clipboard')), copyText }));
vi.mock('$lib/utils/editPresence', async () => ({
  ...(await vi.importActual<object>('$lib/utils/editPresence')),
  watchPresence: () => ({
    query: async () => new Map([['a', [{ tabKey: 'other', dashboardId: 'a', dirty: true, parked: false }]]]),
    handOff: async () => 'timeout',
    announceSaved: () => {},
    close: () => {}
  })
}));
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
  lookupAddress: vi.fn(),
  saveFoundIcon: vi.fn(),
  getIcons: vi.fn(async () => ({ icons: [], categories: [] }))
}));

import * as api from '$lib/utils/api';
import { toast } from '$lib/stores/toast';
import { config, configLoading, resetPartialLoadingForTests, configError, layoutStale } from '$lib/stores/config';
import { isAuthenticated, authChecked, mustChangePassword } from '$lib/stores/auth';
import { LAYOUT_VERSION } from '$lib/layout/geometry';
import type { Config } from '$lib/types';
import AddPage from './+page.svelte';

const whole = (): Config =>
  ({ schemaVersion: 3, layoutVersion: LAYOUT_VERSION, dashboards: [{ id: 'a', name: 'Home', path: '/home', revision: 3, tabs: [{ id: 't', name: 'Main', root: { columns: 48, children: [] } }] }] }) as unknown as Config;
function toasts() {
  let list: Array<{ type: string; message: string }> = [];
  toast.subscribe((t) => (list = t as never))();
  return list;
}

beforeEach(() => {
  toast.clear();
  copyText.mockReset();
  copyText.mockResolvedValue(undefined);
  vi.mocked(api.getConfig).mockResolvedValue(whole());
  vi.mocked(api.lookupAddress).mockResolvedValue({ host: 'example.lan', reached: true, name: 'Example', nameSource: 'title' });
  resetPartialLoadingForTests();
  configError.set(null);
  layoutStale.set(false);
  mustChangePassword.set(false);
  config.set(whole());
  configLoading.set(false);
  isAuthenticated.set(true);
  authChecked.set(true);
});

async function reachCopyDetails() {
  render(AddPage);
  await screen.findByRole('form', { name: 'Add to HOPS' });
  await waitFor(() => expect((screen.getByRole('button', { name: 'Add' }) as HTMLButtonElement).disabled).toBe(false));
  screen.getByRole('button', { name: 'Add' }).click();
  return screen.findByRole('button', { name: 'Copy the details' }, { timeout: 6000 });
}

describe('Add to HOPS copy the details', () => {
  it('copies with copyText and says "Copied the details"', async () => {
    const btn = await reachCopyDetails();
    await fireEvent.click(btn);
    await waitFor(() => expect(copyText).toHaveBeenCalledWith(expect.stringContaining('Address: https://example.lan/')));
    expect((await screen.findByText('Copied the details.')).getAttribute('role')).toBe('status');
    expect(toasts().some((t) => t.type === 'success' && t.message === 'Copied the details')).toBe(true);
  });
  it('says so on the screen, with the details, when copyText throws', async () => {
    copyText.mockRejectedValue(new Error('the browser refused'));
    const btn = await reachCopyDetails();
    await fireEvent.click(btn);
    const note = await screen.findByText(/^Couldn't copy the details \(the browser refused\)\. Select them and press (Ctrl|Cmd)\+C\. The details: /);
    expect(note.textContent).toContain('https://example.lan/');
  });
});
