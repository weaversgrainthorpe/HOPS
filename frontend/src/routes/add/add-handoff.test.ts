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
import { toast } from '#lib/stores/toast.ts';
import { get } from 'svelte/store';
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
  await waitFor(() => expect(screen.getByTestId('presence-note').textContent).toBe(other.editing
    ? '"Home" is open for editing in another tab — the tile will be added to that edit.'
    : 'The tile is saved to "Home" straight away.'));
}

describe('Add to HOPS hands a tile with the page\'s own icon to the tab editing the dashboard', () => {
  it('Retry, after no answer, sends the same id, so the tile is not added twice', async () => {
    await openWithPageIcon();
    screen.getByRole('button', { name: 'Add' }).click();
    await fireEvent.click(await screen.findByRole('button', { name: 'Retry' }, { timeout: 4000 }));
    await waitFor(() => expect(other.sent).toHaveLength(2), { timeout: 4000 });
    expect(other.sent[0]).toBeTruthy();
    expect(other.sent[1]).toBe(other.sent[0]);
    expect((await screen.findByText(/didn't confirm/)).textContent).toMatch(/^Your other tab editing "Home" didn't confirm it took the tile/);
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

  // Names of dashboards read in quotes, as everywhere (R7, R26-3).
  it('the result names the dashboard in quotes: added to the other tab\'s edit, started since, or saved', async () => {
    other.editing = false;
    other.answer = { ok: true };
    await openWithPageIcon();
    other.editing = true;
    screen.getByRole('button', { name: 'Add' }).click();
    expect(await screen.findByText('Added to your edit of "Home" in your other tab. You can close this tab.', {}, { timeout: 4000 })).toBeInTheDocument();
    expect(screen.getByText('"Home" has unsaved changes in another tab now, so the tile went to that edit instead of being saved here.')).toBeInTheDocument();
  });

  it('saved here: "Added … to" names the dashboard in quotes', async () => {
    other.editing = false;
    vi.mocked(api.saveDashboard).mockResolvedValue({ revision: 4, layout: whole() } as never);
    await openWithPageIcon();
    screen.getByRole('button', { name: 'Add' }).click();
    expect(await screen.findByText('Added "Example" to "Home".', {}, { timeout: 4000 })).toBeInTheDocument();
  });

  it.each([
    ['That tab no longer exists.', 'That tab no longer exists'],
    ['that tab is no longer editing this dashboard', 'that tab is no longer editing this dashboard']
  ])("the other tab's reason (%s) is said with one full stop (R25-4)", async (reason, said) => {
    other.answer = { ok: false, reason };
    await openWithPageIcon();
    screen.getByRole('button', { name: 'Add' }).click();
    const words = await screen.findByText(/couldn't take the tile/);
    expect(words.textContent?.trim()).toBe(`Your other tab editing "Home" couldn't take the tile: ${said}. Nothing was added.`);
  });
});

// Left (the browser's Back) while the other tab is asked: the tile is in that tab's unsaved changes, not on the
// dashboard yet, and is lost unless saved there.
describe('Add to HOPS, left while the tile goes to the tab editing the dashboard', () => {
  const left = async (answer: unknown) => {
    toast.clear();
    let end!: (v: unknown) => void;
    other.answer = new Promise((r) => { end = r; });
    vi.mocked(api.lookupAddress).mockResolvedValue({ host: 'example.lan', reached: true, name: 'Example', nameSource: 'title' });
    const page = render(AddPage);
    await screen.findByRole('form', { name: 'Add to HOPS' });
    await waitFor(() => expect((screen.getByLabelText(/^Name/) as HTMLInputElement).value).toBe('Example'));
    screen.getByRole('button', { name: 'Add' }).click();
    await waitFor(() => expect(other.sent).toHaveLength(1), { timeout: 4000 });
    page.unmount();
    end(answer);
    await waitFor(() => expect(get(toast)).toHaveLength(1));
    const said = get(toast).map((t) => `${t.type}:${t.message}`)[0];
    toast.clear();
    return said;
  };

  it('taken: added to its unsaved changes, to be saved there', async () => {
    expect(await left({ ok: true })).toBe('success:Added "Example" to your unsaved changes on "Home" in your other tab. Save there to keep it.');
  });

  it.each([
    ['refused', { ok: false, reason: 'That tab no longer exists.' }, `error:Your other tab editing "Home" couldn't take the tile: That tab no longer exists. Nothing was added. To add it, open Add to HOPS again.`],
    ['no answer', 'timeout', `error:Your other tab editing "Home" didn't confirm it took the tile (no answer within 3 seconds; it may have been closed), so it may not have been added. Nothing was saved from here. Look at "Home" in that tab before you add it again.`]
  ])('%s: what to do next, with no button that is no longer there', async (_what, answer, words) => {
    expect(await left(answer)).toBe(words);
  });
});
