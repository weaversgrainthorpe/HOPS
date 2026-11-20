import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { render, screen, waitFor, fireEvent } from '@testing-library/svelte';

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
  lookupAddress: vi.fn(),
  saveFoundIcon: vi.fn(),
  getIcons: vi.fn(async () => ({ icons: [], categories: [] }))
}));

import * as api from '$lib/utils/api';
import { config, resetPartialLoadingForTests, configError, layoutStale, STILL_SIGNED_OUT_VIEW } from '$lib/stores/config';
import { isAuthenticated, authChecked, mustChangePassword } from '$lib/stores/auth';
import { LAYOUT_VERSION } from '$lib/layout/geometry';
import type { Config } from '$lib/types';
import AddPage from './+page.svelte';

const dash = () => ({ id: 'a', name: 'Home', path: '/home', revision: 3, tabs: [{ id: 't', name: 'Main', root: { columns: 48, children: [] } }] });
const whole = (): Config => ({ schemaVersion: 3, layoutVersion: LAYOUT_VERSION, dashboards: [dash()] }) as unknown as Config;
const signedOut = (): Config => ({ ...whole(), signedOutView: true });

beforeEach(() => {
  vi.mocked(api.lookupAddress).mockReset();
  vi.mocked(api.lookupAddress).mockResolvedValue({ host: 'example.lan', reached: true, name: 'Example', nameSource: 'title' });
  vi.mocked(api.getConfig).mockReset();
  vi.mocked(api.saveDashboardV3).mockReset();
  resetPartialLoadingForTests();
  configError.set(null);
  layoutStale.set(false);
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

// One lookup for every "new tile from an address" route (Task 24): Add to HOPS asks the tile dialog's
// lookup, shows its icon in the tile dialog's icon field, and says when it couldn't look the address up.
describe('Add to HOPS and the address lookup', () => {
  it('fills the name and shows the looked-up icon in the icon field, and adds the tile with it', async () => {
    vi.mocked(api.lookupAddress).mockResolvedValue({
      host: 'example.lan', reached: true, name: 'Proxmox', nameSource: 'app', app: 'Proxmox', iconUrl: '/api/icons/dashboard/proxmox.svg'
    });
    vi.mocked(api.saveDashboardV3).mockResolvedValue({ revision: 4, layout: whole() } as never);
    config.set(whole());
    render(AddPage);
    const form = await screen.findByRole('form', { name: 'Add to HOPS' });
    expect(api.lookupAddress).toHaveBeenCalledWith('https://example.lan/', undefined);
    await waitFor(() => expect(screen.getByTestId('icon-summary-text').textContent).toContain('Dashboard icon: proxmox'));
    expect((screen.getByTestId('icon-summary-image') as HTMLImageElement).getAttribute('src')).toContain('/api/icons/dashboard/proxmox.svg');
    expect((screen.getByLabelText('Name') as HTMLInputElement).value).toBe('Proxmox');
    expect(screen.getByTestId('add-lookup').textContent).toBe('Name and icon filled in from example.lan');
    // The raw image-address field is gone: the icon is the tile dialog's field.
    expect(form.querySelector('#add-icon')).toBeNull();
    screen.getByRole('button', { name: 'Add' }).click();
    await waitFor(() => expect(api.saveDashboardV3).toHaveBeenCalled(), { timeout: 4000 });
    const saved = vi.mocked(api.saveDashboardV3).mock.calls[0][1] as unknown as { tabs: { root: { children: Record<string, unknown>[] } }[] };
    const tile = saved.tabs[0].root.children.find((n) => n.name === 'Proxmox')!;
    expect(tile).toMatchObject({ url: 'https://example.lan/', iconUrl: '/api/icons/dashboard/proxmox.svg' });
    expect(tile.icon ?? '').toBe('');
  });

  it('says "Matched by its icon" for an app recognised by how its favicon looks (Task 28)', async () => {
    vi.mocked(api.lookupAddress).mockResolvedValue({
      host: 'example.lan', reached: true, name: 'Sonarr', nameSource: 'app', app: 'Sonarr',
      iconUrl: '/api/icons/dashboard/sonarr.svg', iconSource: 'looks', iconCheck: 'matched'
    });
    config.set(whole());
    render(AddPage);
    await screen.findByRole('form', { name: 'Add to HOPS' });
    await waitFor(() => expect(screen.getByTestId('add-lookup').textContent).toMatch(/^Matched by its icon \(Sonarr\): name and icon filled in from example\.lan/));
    expect(screen.getByTestId('icon-summary-text').textContent).toContain('Dashboard icon: sonarr');
  });

  it('says so in words when the address could not be looked up, and still adds the tile', async () => {
    vi.mocked(api.lookupAddress).mockResolvedValue({ host: 'example.lan', reached: false, error: 'the name could not be found' });
    vi.mocked(api.saveDashboardV3).mockResolvedValue({ revision: 4, layout: whole() } as never);
    config.set(whole());
    render(AddPage);
    await screen.findByRole('form', { name: 'Add to HOPS' });
    await waitFor(() => expect(screen.getByTestId('add-lookup').textContent).toBe(
      "Couldn't look up this address: the name could not be found. Choose a name and icon yourself."));
    expect(screen.getByTestId('icon-summary-text').textContent).toContain('Default icon');
    screen.getByRole('button', { name: 'Add' }).click();
    await waitFor(() => expect(api.saveDashboardV3).toHaveBeenCalled(), { timeout: 4000 });
  });

  it('says so when HOPS itself could not do the lookup', async () => {
    vi.mocked(api.lookupAddress).mockRejectedValue(new Error('Too many address lookups in the last minute. Wait a moment and try again.'));
    config.set(whole());
    render(AddPage);
    await screen.findByRole('form', { name: 'Add to HOPS' });
    await waitFor(() => expect(screen.getByTestId('add-lookup').textContent).toBe(
      "Couldn't look up this address: Too many address lookups in the last minute. Wait a moment and try again. Choose a name and icon yourself."));
    expect((screen.getByRole('button', { name: 'Add' }) as HTMLButtonElement).disabled).toBe(false);
  });
});

describe('Add to HOPS never adds with an older lookup', () => {
  it('an Address changed and submitted without leaving the field is looked up first', async () => {
    vi.mocked(api.lookupAddress).mockImplementation(async (u: string) =>
      u.includes('grafana')
        ? { host: 'grafana.example.lan', reached: true, name: 'Grafana', nameSource: 'app', app: 'Grafana', iconUrl: '/api/icons/dashboard/grafana.svg' }
        : { host: 'example.lan', reached: true, name: 'Example', nameSource: 'title' });
    vi.mocked(api.saveDashboardV3).mockResolvedValue({ revision: 4, layout: whole() } as never);
    config.set(whole());
    render(AddPage);
    await screen.findByRole('form', { name: 'Add to HOPS' });
    await waitFor(() => expect((screen.getByLabelText('Name') as HTMLInputElement).value).toBe('Example'));
    await fireEvent.input(screen.getByLabelText('Address'), { target: { value: 'https://grafana.example.lan/' } });
    await fireEvent.submit(screen.getByRole('form', { name: 'Add to HOPS' })); // Enter: no blur
    await waitFor(() => expect(api.saveDashboardV3).toHaveBeenCalled(), { timeout: 4000 });
    expect(api.lookupAddress).toHaveBeenLastCalledWith('https://grafana.example.lan/', undefined);
    const saved = vi.mocked(api.saveDashboardV3).mock.calls[0][1] as unknown as { tabs: { root: { children: Record<string, unknown>[] } }[] };
    expect(saved.tabs[0].root.children.at(-1)).toMatchObject({ name: 'Grafana', url: 'https://grafana.example.lan/', iconUrl: '/api/icons/dashboard/grafana.svg' });
  });
});

describe("Add to HOPS and the page's own icon", () => {
  const fav = 'data:image/png;base64,iVBORw0KGgoAAAANSUhEUg==';
  it('is offered by the lookup, saved to the icon library at Add, and the tile uses the library address', async () => {
    vi.mocked(api.lookupAddress).mockResolvedValue({ host: 'example.lan', reached: true, name: 'Plain box', nameSource: 'title', iconUrl: fav, iconSource: 'page' });
    vi.mocked(api.saveFoundIcon).mockResolvedValue({ url: '/icons/found-abc.png', created: true });
    vi.mocked(api.saveDashboardV3).mockResolvedValue({ revision: 4, layout: whole() } as never);
    config.set(whole());
    render(AddPage);
    await screen.findByRole('form', { name: 'Add to HOPS' });
    await waitFor(() => expect(screen.getByTestId('icon-summary-text').textContent).toContain("The page's own icon"));
    expect(api.saveFoundIcon).not.toHaveBeenCalled();
    screen.getByRole('button', { name: 'Add' }).click();
    await waitFor(() => expect(api.saveDashboardV3).toHaveBeenCalled(), { timeout: 4000 });
    expect(api.saveFoundIcon).toHaveBeenCalledWith(fav, 'Plain box');
    const saved = vi.mocked(api.saveDashboardV3).mock.calls[0][1] as unknown as { tabs: { root: { children: Record<string, unknown>[] } }[] };
    expect(saved.tabs[0].root.children.at(-1)).toMatchObject({ iconUrl: '/icons/found-abc.png' });
  });

  it('is not saved when the Add is refused before it is made', async () => {
    vi.mocked(api.lookupAddress).mockResolvedValue({ host: 'example.lan', reached: true, name: 'Plain box', nameSource: 'title', iconUrl: fav, iconSource: 'page' });
    vi.mocked(api.saveFoundIcon).mockReset();
    config.set(whole());
    render(AddPage);
    await screen.findByRole('form', { name: 'Add to HOPS' });
    await waitFor(() => expect(screen.getByTestId('icon-summary-text').textContent).toContain("The page's own icon"));
    layoutStale.set(true);
    screen.getByRole('button', { name: 'Add' }).click();
    await waitFor(() => expect(screen.getByRole('alert').textContent).toContain('The layout is refreshing'));
    expect(api.saveFoundIcon).not.toHaveBeenCalled();
  });

  it('if it cannot be saved, nothing is added and that is said', async () => {
    vi.mocked(api.lookupAddress).mockResolvedValue({ host: 'example.lan', reached: true, name: 'Plain box', nameSource: 'title', iconUrl: fav, iconSource: 'page' });
    vi.mocked(api.saveFoundIcon).mockRejectedValue(new Error("The page's icon couldn't be saved to the icon library: it can't be decoded as an image"));
    vi.mocked(api.saveDashboardV3).mockReset();
    config.set(whole());
    render(AddPage);
    await screen.findByRole('form', { name: 'Add to HOPS' });
    await waitFor(() => expect(screen.getByTestId('icon-summary-text').textContent).toContain("The page's own icon"));
    screen.getByRole('button', { name: 'Add' }).click();
    await waitFor(() => expect(screen.getByRole('alert').textContent).toContain("The tile was not added: The page's icon couldn't be saved"));
    expect(api.saveDashboardV3).not.toHaveBeenCalled();
  });
});

// Task 92: a narrow screen (480 px and narrower) shows dashboards only: Add to HOPS shows the plain panel,
// and the sign-in dialog never opens there.
describe('Add to HOPS on a narrow screen', () => {
  const realMatchMedia = window.matchMedia;
  beforeEach(() => {
    window.matchMedia = ((query: string) => ({
      ...realMatchMedia(query),
      matches: query === '(max-width: 480px)',
      addEventListener: () => {},
      removeEventListener: () => {}
    })) as typeof window.matchMedia;
  });
  afterEach(() => {
    window.matchMedia = realMatchMedia;
  });

  for (const signedIn of [false, true]) {
    it(`${signedIn ? 'signed in' : 'signed out'}: the panel, no form and no sign-in dialog`, () => {
      isAuthenticated.set(signedIn);
      config.set(whole());
      render(AddPage);
      expect(screen.getByTestId('needs-bigger-screen').textContent).toContain('Adding a page to HOPS needs a bigger screen.');
      expect(screen.queryByRole('form', { name: 'Add to HOPS' })).toBeNull();
      expect(screen.queryByRole('dialog')).toBeNull();
    });
  }
});
