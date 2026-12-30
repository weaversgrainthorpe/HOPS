import { describe, it, expect, beforeEach, vi } from 'vitest';
import { READ_FORMAT } from '#lib/generated/wire.ts';
import { render, screen, waitFor, fireEvent } from '@testing-library/svelte';

// Add to HOPS hands the tile to the tab that is editing the dashboard with unsaved changes. That tab knows a tile it
// has already taken by the id sent with it, so a Retry adds nothing twice, whatever icon the tile has.
const other = vi.hoisted(() => ({ editing: true, sent: [] as string[], answer: 'timeout' as unknown }));
vi.mock('#lib/utils/editPresence.ts', async () => ({
  ...(await vi.importActual<object>('#lib/utils/editPresence.ts')),
  watchPresence: (onChange: (p: unknown) => void) => ({
    query: async () => {
      const p = new Map(other.editing ? [['a', [{ tabKey: 'other', dashboardId: 'a', dirty: true, parked: false }]]] : []);
      onChange(p);
      return p;
    },
    handOff: async (p: { addId: string }) => {
      other.sent.push(p.addId);
      return other.answer;
    },
    announceSaved: () => {},
    close: () => {}
  })
}));
import { setPage } from '../../test/mocks/app/page.svelte';
setPage({ url: new URL('http://localhost/add?url=https%3A%2F%2Fexample.lan%2F&title=Example'), params: {}, route: { id: '/add' } });
vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), afterNavigate: () => {}, beforeNavigate: () => {} }));
vi.mock('#lib/utils/api.ts', async () => ({
  ...(await vi.importActual<object>('#lib/utils/api.ts')),
  getConfig: vi.fn(),
  saveDashboard: vi.fn(),
  lookupAddress: vi.fn(),
  addFoundIcon: vi.fn()
}));

import * as api from '#lib/utils/api.ts';
import { config, configLoading, resetPartialLoadingForTests, configError, layoutStale } from '#lib/stores/config.ts';
import { isAuthenticated, authChecked, mustChangePassword } from '#lib/stores/auth.ts';
import type { Config } from '#lib/types/index.ts';
import AddPage from './+page.svelte';

const whole = (): Config =>
  ({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ id: 'a', name: 'Home', path: '/home', position: 0, adminOnly: false, revision: 3, tabs: [{ id: 't', name: 'Main', stopsStatusChecks: false, items: [] }] }] }) as unknown as Config;

beforeEach(() => {
  other.editing = true;
  other.sent = [];
  other.answer = 'timeout';
  vi.mocked(api.saveDashboard).mockReset();
  vi.mocked(api.getConfig).mockResolvedValue(whole());
  // The page has an icon of its own, which HOPS offers: Add makes it one of your icons first.
  vi.mocked(api.lookupAddress).mockResolvedValue({ host: 'example.lan', reached: true, name: 'Example', nameSource: 'title', iconUrl: 'data:image/png;base64,iVBORw0KGgoAAAANSUhEUg==', iconSource: 'page' });
  vi.mocked(api.addFoundIcon).mockResolvedValue({ entry: { ref: 'yours:7', name: 'Example', address: '/pictures/7.png' }, reused: false, notice: '' } as never);
  resetPartialLoadingForTests();
  configError.set(null);
  layoutStale.set(false);
  mustChangePassword.set(false);
  config.set(whole());
  configLoading.set(false);
  isAuthenticated.set(true);
  authChecked.set(true);
});

async function openWithPageIcon() {
  render(AddPage);
  await screen.findByRole('form', { name: 'Add to HOPS' });
  await waitFor(() => expect(screen.getByTestId('icon-summary-text').textContent).toContain("The page's own icon"));
  await waitFor(() => expect(screen.getByTestId('presence-note').textContent).toContain(other.editing ? 'the tile will be added to that edit' : 'straight away'));
}

describe('Add to HOPS hands a tile with the page\'s own icon to the tab editing the dashboard', () => {
  it('Retry, after no answer, sends the same id, so the tile is not added twice', async () => {
    await openWithPageIcon();
    screen.getByRole('button', { name: 'Add' }).click();
    await fireEvent.click(await screen.findByRole('button', { name: 'Retry' }, { timeout: 4000 }));
    await waitFor(() => expect(other.sent).toHaveLength(2), { timeout: 4000 });
    expect(other.sent[0]).toBeTruthy();
    expect(other.sent[1]).toBe(other.sent[0]);
    expect(api.addFoundIcon).toHaveBeenCalledTimes(1);
  });

  it('an edit that started since the page opened gets the tile with an id too', async () => {
    other.editing = false;
    await openWithPageIcon();
    other.editing = true;
    screen.getByRole('button', { name: 'Add' }).click();
    await waitFor(() => expect(other.sent).toHaveLength(1), { timeout: 4000 });
    expect(other.sent[0]).toBeTruthy();
    expect(api.saveDashboard).not.toHaveBeenCalled();
  });

  it.each([
    ['That tab no longer exists.', 'That tab no longer exists'],
    ['that tab is no longer editing this dashboard', 'that tab is no longer editing this dashboard']
  ])("the other tab's reason (%s) is said with one full stop (R25-4)", async (reason, said) => {
    other.answer = { ok: false, reason };
    await openWithPageIcon();
    screen.getByRole('button', { name: 'Add' }).click();
    const words = await screen.findByText(/couldn't take the tile/);
    expect(words.textContent?.trim()).toBe(`Your other tab editing Home couldn't take the tile: ${said}. Nothing was added.`);
  });
});
