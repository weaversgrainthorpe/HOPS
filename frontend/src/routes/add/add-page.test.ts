import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { READ_FORMAT } from '#lib/generated/wire.ts';
import { render, screen, waitFor, fireEvent, within } from '@testing-library/svelte';

// Add to HOPS writes a whole dashboard from the store: it must never save from the signed-out view
// (loaded before signing in, without some tile settings), and a refusal to get past it is shown.

import { setPage } from '../../test/mocks/app/page.svelte';
setPage({ url: new URL('http://localhost/add?url=https%3A%2F%2Fexample.lan%2F&title=Example&icon=https%3A%2F%2Fexample.lan%2Ffav.png'), params: {}, route: { id: '/add' } });
// `from`: the page /add was reached from inside HOPS (null: loaded fresh, as the bookmark's new tab is).
const nav = vi.hoisted(() => ({ from: null as { url: URL } | null }));
vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), afterNavigate: (cb: (n: typeof nav) => void) => cb(nav), beforeNavigate: () => {} }));
vi.mock('#lib/utils/api.ts', async () => ({
  ...(await vi.importActual<object>('#lib/utils/api.ts')),
  getConfig: vi.fn(),
  saveDashboard: vi.fn(),
  lookupAddress: vi.fn(),
  addFoundIcon: vi.fn()
}));

/** What placing the new tile throws, when a test breaks it. */
const placing = vi.hoisted(() => ({ error: null as Error | null }));
vi.mock('#lib/editor/editorActions.ts', async () => {
  const real = await vi.importActual<typeof import('#lib/editor/editorActions.ts')>('#lib/editor/editorActions.ts');
  return { ...real, withNewTile: (...a: Parameters<typeof real.withNewTile>) => { if (placing.error) throw placing.error; return real.withNewTile(...a); } };
});

import { goto } from '$app/navigation';
import { TreeOpError } from '#lib/editor/treeOps.ts';
import * as api from '#lib/utils/api.ts';
import { config, resetPartialLoadingForTests, configError, configLoading, layoutStale, STILL_SIGNED_OUT_VIEW } from '#lib/stores/config.ts';
import { isAuthenticated, authChecked, mustChangePassword } from '#lib/stores/auth.ts';
import { HopsUnreachableError, SIGNED_OUT_TEXT } from '#lib/utils/errors.ts';
import type { Config } from '#lib/types/index.ts';
import { FOUND_ICON_NOTE } from '#lib/utils/addressLookup.ts';
import type { PictureEntry } from '#lib/generated/wire.ts';
import { begin, holdBusy, resetEditSessionForTests, session } from '#lib/stores/editSession.ts';
import { toast } from '#lib/stores/toast.ts';
import { MAX_DASHBOARD_NODES } from '#lib/generated/layout.ts';
import { revealRequest } from '#lib/stores/reveal.ts';
import { get } from 'svelte/store';
import AddPage from './+page.svelte';
import { everyLine } from '../../test/everyLine';

const dash = () => ({ id: 'a', name: 'Home', path: '/home', position: 0, adminOnly: false, revision: 3, tabs: [{ id: 't', name: 'Main', stopsStatusChecks: false, items: [] }] });
const whole = (): Config => ({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [dash()] }) as unknown as Config;
const signedOut = (): Config => ({ ...whole(), signedOutView: true });

beforeEach(() => {
  vi.mocked(api.lookupAddress).mockReset();
  vi.mocked(api.lookupAddress).mockResolvedValue({ host: 'example.lan', reached: true, name: 'Example', nameSource: 'title' });
  vi.mocked(api.getConfig).mockReset();
  vi.mocked(api.saveDashboard).mockReset();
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
    expect(api.saveDashboard).not.toHaveBeenCalled();
  });
});

describe('Add to HOPS, Cancel', () => {
  it("back to an address that isn't one of HOPS's pages opens it as a full page load (goto refuses such an address)", async () => {
    // Only its # differs from this page's address: the one full load jsdom can do.
    const there = `${location.pathname}#came-from`;
    nav.from = { url: new URL(there, location.origin) };
    try {
      vi.mocked(goto).mockImplementationOnce(async () => { throw new Error('no such route'); });
      config.set(whole());
      render(AddPage);
      await fireEvent.click(await screen.findByRole('button', { name: 'Cancel' }));
      await waitFor(() => expect(location.hash).toBe('#came-from'));
      expect(goto).toHaveBeenCalledWith(there);
    } finally {
      nav.from = null;
      history.replaceState(null, '', location.pathname);
    }
  });
});

// F5: Cancel said nothing would be added while the tile was on its way. As in the tile dialog, it is off until HOPS answers.
describe('Add to HOPS while the tile is being added', () => {
  beforeEach(() => configLoading.set(false));
  const held = () => (screen.getByRole('form', { name: 'Add to HOPS' }) as HTMLElement).inert === true; // (jsdom keeps only the property)
  const adding = async () => {
    let answer!: { ok: (r: unknown) => void; fail: (e: unknown) => void };
    vi.mocked(api.saveDashboard).mockImplementation(() => new Promise((ok, fail) => { answer = { ok, fail }; }) as never);
    toast.clear();
    config.set(whole());
    const page = render(AddPage);
    await screen.findByRole('form', { name: 'Add to HOPS' });
    await waitFor(() => expect((screen.getByLabelText(/^Name/) as HTMLInputElement).value).toBe('Example'));
    expect(screen.getByRole('button', { name: 'Cancel' })).toBeEnabled();
    screen.getByRole('button', { name: 'Add' }).click();
    await waitFor(() => expect(api.saveDashboard).toHaveBeenCalled(), { timeout: 4000 });
    return { page, answer };
  };
  const done = { id: 'a', revision: 4, layout: whole() };
  const UNSURE = `HOPS couldn't tell whether the tile was added. Open "Home" and look before you click Add again.`;

  it('Cancel is off and Add says Adding…; a refusal turns both on again with the reason', async () => {
    const { answer } = await adding();
    expect(screen.getByRole('button', { name: 'Cancel' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Adding…' })).toBeDisabled();
    expect(held()).toBe(true); // nothing typed meanwhile, which the tile on its way wouldn't have
    answer.fail(api.withHopsAnswer(api.withHttpStatus(new Error('The disk is full.'), 500)));
    await waitFor(() => expect(screen.getByRole('alert').textContent).toBe('The tile was not added: The disk is full.'));
    expect(held()).toBe(false);
    expect(screen.getByRole('button', { name: 'Cancel' })).toBeEnabled();
    expect(screen.getByRole('button', { name: 'Add' })).toBeEnabled();
  });

  it.each([
    // HOPS may have added it: never "not added", or adding it again makes a second one.
    ['no answer came', new HopsUnreachableError(), `No clear answer came back from HOPS. ${UNSURE}`],
    ['a proxy answered', api.withHttpStatus(new Error('Bad gateway'), 502), `An error came from between this browser and HOPS, not from HOPS itself. ${UNSURE}`],
    ['signed out meanwhile', new Error(SIGNED_OUT_TEXT), 'You were signed out, so the tile was not added. Sign in and click Add again.']
  ])('%s: said over the buttons, which are on again', async (_what, why, words) => {
    const { answer } = await adding();
    answer.fail(why);
    await waitFor(() => expect(screen.getByRole('alert').textContent).toBe(words));
    expect(screen.getByRole('button', { name: 'Cancel' })).toBeEnabled();
    expect(screen.getByRole('button', { name: 'Add' })).toBeEnabled();
    // Not known: the dashboards are read again, so a look at them shows what is there now.
    expect(vi.mocked(api.getConfig).mock.calls.length > 0).toBe(words.endsWith(UNSURE));
  });

  it.each([
    ['added', (a: { ok: (r: unknown) => void }) => a.ok(done), 'success:Added "Example" to "Home".'],
    ['no answer came', (a: { fail: (e: unknown) => void }) => a.fail(new HopsUnreachableError()), `error:No clear answer came back from HOPS. ${UNSURE.replace('click Add again', 'add it again')}`],
    ['HOPS may have added it', (a: { fail: (e: unknown) => void }) => a.fail(new Error("HOPS may have saved your changes, but this page couldn't read its answer, so it can't tell. Reload the page to check.")),
      `error:HOPS may have added the tile, but this page couldn't read its answer, so it can't tell. Open "Home" and look before you add it again.`],
    ['refused', (a: { fail: (e: unknown) => void }) => a.fail(api.withHopsAnswer(api.withHttpStatus(new Error('The disk is full.'), 500))), 'error:The tile was not added: The disk is full. To add it, open Add to HOPS again.'],
    ['signed out', (a: { fail: (e: unknown) => void }) => a.fail(new Error(SIGNED_OUT_TEXT)), 'error:You were signed out, so the tile was not added. To add it, open Add to HOPS again.'],
    ['the dashboard was changed', (a: { fail: (e: unknown) => void }) => a.fail(new api.ConflictError('a', 5)), 'error:That dashboard was changed somewhere else, so the tile was not added. To add it, open Add to HOPS again.']
  ])('the page was left meanwhile (the browser\'s Back): how it ended is still said: %s', async (_what, end, words) => {
    const { page, answer } = await adding();
    page.unmount();
    end(answer as never);
    await waitFor(() => expect(get(toast).map((t) => `${t.type}:${t.message}`).filter((t) => /Example|not added|was added|have added/.test(t))).toEqual([words]), { timeout: 1500 });
    toast.clear();
  });

  it('left before it was sent, while the other tabs are asked: it is still added, and said', async () => {
    vi.mocked(api.saveDashboard).mockResolvedValue(done as never);
    toast.clear();
    config.set(whole());
    const page = render(AddPage);
    await screen.findByRole('form', { name: 'Add to HOPS' });
    await waitFor(() => expect((screen.getByLabelText(/^Name/) as HTMLInputElement).value).toBe('Example'));
    screen.getByRole('button', { name: 'Add' }).click();
    await waitFor(() => expect(screen.getByRole('button', { name: 'Adding…' })).toBeDisabled());
    expect(api.saveDashboard).not.toHaveBeenCalled();
    page.unmount();
    await waitFor(() => expect(get(toast).map((t) => t.message)).toContain('Added "Example" to "Home".'), { timeout: 4000 });
    toast.clear();
  });

  it('left while its address is still being looked up: nothing is added, and that is said', async () => {
    const found: ((r: unknown) => void)[] = [];
    vi.mocked(api.lookupAddress).mockImplementation(() => new Promise((r) => { found.push(r); }) as never);
    toast.clear();
    config.set(whole());
    const page = render(AddPage);
    await screen.findByRole('form', { name: 'Add to HOPS' });
    await fireEvent.input(screen.getByLabelText(/^Name/), { target: { value: 'Example' } });
    screen.getByRole('button', { name: 'Add' }).click();
    await waitFor(() => expect(screen.getByRole('button', { name: 'Adding…' })).toBeDisabled());
    expect(held()).toBe(true);
    page.unmount();
    for (const answer of found) answer({ host: 'example.lan', reached: true, name: 'Example', nameSource: 'title' });
    await waitFor(() => expect(get(toast).map((t) => t.message)).toEqual(['The tile was not added: you left the Add to HOPS page first. To add it, open Add to HOPS again.']));
    expect(api.saveDashboard).not.toHaveBeenCalled();
    toast.clear();
  });
});

// One lookup for every "new tile from an address" route (Task 24): Add to HOPS asks the tile dialog's
// lookup, shows its icon in the tile dialog's icon field, and says when it couldn't look the address up.
describe('Add to HOPS and the address lookup', () => {
  it('fills the name and shows the looked-up icon in the icon field, and adds the tile with it', async () => {
    vi.mocked(api.lookupAddress).mockResolvedValue({
      host: 'example.lan', reached: true, name: 'Proxmox', nameSource: 'app', app: 'Proxmox', iconUrl: '/api/icons/dashboard/proxmox.svg', iconRef: 'app:proxmox'
    });
    vi.mocked(api.saveDashboard).mockResolvedValue({ revision: 4, layout: whole() } as never);
    config.set(whole());
    render(AddPage);
    const form = await screen.findByRole('form', { name: 'Add to HOPS' });
    // The bookmark's page icon goes to the lookup with its page (fetched like the page, never linked to).
    expect(api.lookupAddress).toHaveBeenCalledWith('https://example.lan/', 'https://example.lan/fav.png');
    await waitFor(() => expect(screen.getByTestId('icon-summary-text').textContent).toContain('Dashboard icon: proxmox'));
    // Drawn in its version for the (default dark) theme (Task 115); the tile keeps proxmox.svg.
    expect((screen.getByTestId('icon-summary-image') as HTMLImageElement).getAttribute('src')).toContain('/api/icons/dashboard/proxmox-light.svg');
    expect((screen.getByLabelText('Name') as HTMLInputElement).value).toBe('Proxmox');
    expect(screen.getByTestId('add-lookup').textContent).toBe('Name and icon filled in from example.lan');
    // The raw image-address field is gone: the icon is the tile dialog's field.
    expect(form.querySelector('#add-icon')).toBeNull();
    screen.getByRole('button', { name: 'Add' }).click();
    await waitFor(() => expect(api.saveDashboard).toHaveBeenCalled(), { timeout: 4000 });
    const saved = vi.mocked(api.saveDashboard).mock.calls[0][1] as unknown as { tabs: { items: Record<string, unknown>[] }[] };
    const tile = saved.tabs[0].items.find((n) => n.name === 'Proxmox')!;
    // The app's icon is held as its key (phase 3.2b step 12).
    expect(tile).toMatchObject({ link: { url: 'https://example.lan/', statusCheck: false }, icon: 'app:proxmox' });
    expect(tile).not.toHaveProperty('iconUrl');
  });

  it('while the tile is being added, Add looks busy, not only off', async () => {
    vi.mocked(api.lookupAddress).mockResolvedValue({ host: 'example.lan', reached: true, name: 'Proxmox', nameSource: 'app' } as never);
    let answer!: (v: unknown) => void;
    vi.mocked(api.saveDashboard).mockImplementationOnce(() => new Promise((r) => (answer = r)) as never);
    config.set(whole());
    render(AddPage);
    await screen.findByRole('form', { name: 'Add to HOPS' });
    await waitFor(() => expect((screen.getByLabelText('Name') as HTMLInputElement).value).toBe('Proxmox'));
    const add = document.querySelector('button[type="submit"]') as HTMLButtonElement;
    add.click();
    await waitFor(() => expect(add.getAttribute('aria-busy')).toBe('true'));
    await waitFor(() => expect(api.saveDashboard).toHaveBeenCalled(), { timeout: 4000 });
    answer({ revision: 4, layout: whole() });
    await screen.findByText(/^Added "Proxmox" to /);
  });

  it('says so in words when the address could not be looked up, and still adds the tile', async () => {
    vi.mocked(api.lookupAddress).mockResolvedValue({ host: 'example.lan', reached: false, error: 'the name could not be found' });
    vi.mocked(api.saveDashboard).mockResolvedValue({ revision: 4, layout: whole() } as never);
    config.set(whole());
    render(AddPage);
    await screen.findByRole('form', { name: 'Add to HOPS' });
    await waitFor(() => expect(screen.getByTestId('add-lookup').textContent).toBe(
      "Couldn't look up this address: the name could not be found. Choose a name and icon yourself."));
    expect(screen.getByTestId('icon-summary-text').textContent).toContain('Default icon');
    screen.getByRole('button', { name: 'Add' }).click();
    await waitFor(() => expect(api.saveDashboard).toHaveBeenCalled(), { timeout: 4000 });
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
        ? { host: 'grafana.example.lan', reached: true, name: 'Grafana', nameSource: 'app', app: 'Grafana', iconUrl: '/api/icons/dashboard/grafana.svg', iconRef: 'app:grafana' }
        : { host: 'example.lan', reached: true, name: 'Example', nameSource: 'title' });
    vi.mocked(api.saveDashboard).mockResolvedValue({ revision: 4, layout: whole() } as never);
    config.set(whole());
    render(AddPage);
    await screen.findByRole('form', { name: 'Add to HOPS' });
    await waitFor(() => expect((screen.getByLabelText('Name') as HTMLInputElement).value).toBe('Example'));
    await fireEvent.input(screen.getByLabelText('Address'), { target: { value: 'https://grafana.example.lan/' } });
    await fireEvent.submit(screen.getByRole('form', { name: 'Add to HOPS' })); // Enter: no blur
    await waitFor(() => expect(api.saveDashboard).toHaveBeenCalled(), { timeout: 4000 });
    // Another page: the bookmark's icon is not its own, so it isn't sent.
    expect(api.lookupAddress).toHaveBeenLastCalledWith('https://grafana.example.lan/', undefined);
    const saved = vi.mocked(api.saveDashboard).mock.calls[0][1] as unknown as { tabs: { items: Record<string, unknown>[] }[] };
    expect(saved.tabs[0].items.at(-1)).toMatchObject({ name: 'Grafana', link: { url: 'https://grafana.example.lan/' }, icon: 'app:grafana' });
  });
});

// Phase 3.4 (the R3.2b step 12 carry-over): a page's own icon is offered by the lookup, shown as it will be used, and
// saved as one of your icons only at Add, once the checks have passed; the tile holds the answer's pointer.
describe("Add to HOPS and the page's own icon", () => {
  const fav = 'data:image/png;base64,iVBORw0KGgoAAAANSUhEUg==';
  const entry: PictureEntry = { ref: 'yours:7', name: 'Plain box', address: '/pictures/7.png' } as PictureEntry;
  beforeEach(() => {
    vi.mocked(api.addFoundIcon).mockReset();
    vi.mocked(api.lookupAddress).mockResolvedValue({ host: 'example.lan', reached: true, name: 'Plain box', nameSource: 'title', iconUrl: fav, iconSource: 'page' });
  });
  afterEach(() => resetEditSessionForTests());

  it('is offered by the lookup, saved as one of your icons at Add, and the tile holds its pointer', async () => {
    vi.mocked(api.addFoundIcon).mockResolvedValue({ entry, reused: false, notice: '' } as never);
    vi.mocked(api.saveDashboard).mockResolvedValue({ revision: 4, layout: whole() } as never);
    config.set(whole());
    render(AddPage);
    await screen.findByRole('form', { name: 'Add to HOPS' });
    await waitFor(() => expect(screen.getByTestId('icon-summary-text').textContent).toContain("The page's own icon"));
    expect(screen.getByTestId('add-lookup').textContent).toBe(`Name filled in from the page title; icon: ${FOUND_ICON_NOTE}`);
    expect(api.addFoundIcon).not.toHaveBeenCalled();
    screen.getByRole('button', { name: 'Add' }).click();
    await waitFor(() => expect(api.saveDashboard).toHaveBeenCalled(), { timeout: 4000 });
    expect(api.addFoundIcon).toHaveBeenCalledWith(fav, 'Plain box');
    const saved = vi.mocked(api.saveDashboard).mock.calls[0][1] as unknown as { tabs: { items: Record<string, unknown>[] }[] };
    expect(saved.tabs[0].items.at(-1)).toMatchObject({ name: 'Plain box', icon: 'yours:7' });
    expect(JSON.stringify(saved)).not.toContain(fav);
  });

  it('into the unsaved changes: the tile holds the pointer and the entry is added to the draft\'s icons as sent', async () => {
    vi.mocked(api.addFoundIcon).mockResolvedValue({ entry, reused: true, notice: '' } as never);
    config.set(whole());
    begin('a');
    render(AddPage);
    await screen.findByRole('form', { name: 'Add to HOPS' });
    await waitFor(() => expect(screen.getByTestId('icon-summary-text').textContent).toContain("The page's own icon"));
    screen.getByRole('button', { name: 'Add' }).click();
    await waitFor(() => expect(get(session)!.draft.tabs[0].items).toHaveLength(1), { timeout: 4000 });
    expect(get(session)!.draft.tabs[0].items[0]).toMatchObject({ icon: 'yours:7' });
    expect(get(session)!.draft.icons).toContainEqual(entry);
  });

  it('is not saved when the Add is refused before it is made', async () => {
    config.set(whole());
    render(AddPage);
    await screen.findByRole('form', { name: 'Add to HOPS' });
    await waitFor(() => expect(screen.getByTestId('icon-summary-text').textContent).toContain("The page's own icon"));
    layoutStale.set(true);
    screen.getByRole('button', { name: 'Add' }).click();
    await waitFor(() => expect(screen.getByRole('alert').textContent).toContain('The layout is refreshing'));
    expect(api.addFoundIcon).not.toHaveBeenCalled();
  });

  it('is not saved when the tile has no name', async () => {
    vi.mocked(api.addFoundIcon).mockResolvedValue({ entry, reused: false, notice: '' } as never);
    config.set(whole());
    render(AddPage);
    await screen.findByRole('form', { name: 'Add to HOPS' });
    await waitFor(() => expect(screen.getByTestId('icon-summary-text').textContent).toContain("The page's own icon"));
    await fireEvent.input(screen.getByLabelText('Name'), { target: { value: '  ' } });
    screen.getByRole('button', { name: 'Add' }).click();
    await waitFor(() => expect(document.querySelector('#add-error')?.textContent).toBe('A tile needs a name.'));
    expect(api.addFoundIcon).not.toHaveBeenCalled();
    // Still the page's own icon, for the next Add.
    expect(screen.getByTestId('icon-summary-text').textContent).toContain("The page's own icon");
  });

  it('HOPS may have added the tile: said as that, with a look at the dashboard before adding it again', async () => {
    vi.mocked(api.saveDashboard).mockRejectedValue(new Error("HOPS may have saved your changes, but this page couldn't read its answer, so it can't tell. Reload the page to check."));
    vi.mocked(api.lookupAddress).mockResolvedValue({ host: 'example.lan', reached: true, name: 'Example', nameSource: 'title' });
    config.set(whole());
    render(AddPage);
    await screen.findByRole('form', { name: 'Add to HOPS' });
    await waitFor(() => expect((screen.getByLabelText(/^Name/) as HTMLInputElement).value).toBe('Example'));
    screen.getByRole('button', { name: 'Add' }).click();
    await waitFor(() => expect(screen.getByRole('alert').textContent).toBe(
      `HOPS may have added the tile, but this page couldn't read its answer, so it can't tell. Open "Home" and look before you click Add again.`), { timeout: 4000 });
  });

  it('if it cannot be saved, nothing is added and that is said', async () => {
    vi.mocked(api.addFoundIcon).mockRejectedValue(new Error("The picture can't be used: it can't be decoded as an image"));
    config.set(whole());
    render(AddPage);
    await screen.findByRole('form', { name: 'Add to HOPS' });
    await waitFor(() => expect(screen.getByTestId('icon-summary-text').textContent).toContain("The page's own icon"));
    screen.getByRole('button', { name: 'Add' }).click();
    await waitFor(() => expect(screen.getByRole('alert').textContent).toBe(
      "The tile was not added: The picture can't be used: it can't be decoded as an image. Choose another icon, or No icon, and click Add again."));
    expect(api.saveDashboard).not.toHaveBeenCalled();
  });

  it("HOPS can't be reached while the icon is saved: Add again once it answers, and nothing about the icon", async () => {
    vi.mocked(api.addFoundIcon).mockRejectedValue(new HopsUnreachableError());
    config.set(whole());
    render(AddPage);
    await screen.findByRole('form', { name: 'Add to HOPS' });
    await waitFor(() => expect(screen.getByTestId('icon-summary-text').textContent).toContain("The page's own icon"));
    screen.getByRole('button', { name: 'Add' }).click();
    await waitFor(() => expect(screen.getByRole('alert').textContent).toBe("The tile was not added: HOPS couldn't be reached. Click Add again once HOPS answers."));
    expect(api.saveDashboard).not.toHaveBeenCalled();
  });

  it.each([
    ['refused', new Error("The picture can't be used: it can't be decoded as an image"), "The picture can't be used: it can't be decoded as an image"],
    ["HOPS can't be reached", new HopsUnreachableError(), "HOPS couldn't be reached"],
    ['signed out', new Error(SIGNED_OUT_TEXT), 'You were signed out']
  ])('left while the icon is saved (%s): why, and a next step that is there wherever you are', async (_what, why, said) => {
    let fail!: (e: unknown) => void;
    vi.mocked(api.addFoundIcon).mockImplementation(() => new Promise((_ok, no) => { fail = no; }) as never);
    toast.clear();
    config.set(whole());
    const page = render(AddPage);
    await screen.findByRole('form', { name: 'Add to HOPS' });
    await waitFor(() => expect(screen.getByTestId('icon-summary-text').textContent).toContain("The page's own icon"));
    screen.getByRole('button', { name: 'Add' }).click();
    await waitFor(() => expect(api.addFoundIcon).toHaveBeenCalled());
    page.unmount();
    fail(why);
    await waitFor(() => expect(get(toast).map((t) => t.message)).toEqual([`The tile was not added: ${said}. To add it, open Add to HOPS again.`]));
    expect(api.saveDashboard).not.toHaveBeenCalled();
    toast.clear();
  });

  it('signed out meanwhile: only that, with nothing about the icon, which was never the trouble', async () => {
    vi.mocked(api.addFoundIcon).mockRejectedValue(new Error(SIGNED_OUT_TEXT));
    config.set(whole());
    render(AddPage);
    await screen.findByRole('form', { name: 'Add to HOPS' });
    await waitFor(() => expect(screen.getByTestId('icon-summary-text').textContent).toContain("The page's own icon"));
    screen.getByRole('button', { name: 'Add' }).click();
    await waitFor(() => expect(screen.getByRole('alert').textContent).toBe('The tile was not added: You were signed out. Click Add again.'));
    expect(api.saveDashboard).not.toHaveBeenCalled();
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

// A dashboard may have no tabs yet: where the page starts from it, the other dashboards can still be chosen.
describe('Add to HOPS, starting from a dashboard with no tabs', () => {
  it('shows where it can go, with nothing chosen yet, instead of waiting for ever', async () => {
    const c = whole();
    c.dashboards = [{ ...c.dashboards[0], id: 'none', name: 'Empty one', path: '/none', tabs: [] }, { ...c.dashboards[0], position: 1 }] as never;
    vi.mocked(api.saveDashboard).mockResolvedValue({ revision: 4, layout: c } as never);
    config.set(c);
    render(AddPage);
    await screen.findByRole('form', { name: 'Add to HOPS' });
    await waitFor(() => expect(screen.queryByText('Loading…')).toBeNull());
    const tree = within(screen.getByRole('tree', { name: 'Where it goes' }));
    expect(tree.queryByRole('treeitem', { selected: true })).toBeNull();
    expect(document.querySelector('#add-where-hint')?.textContent?.trim()).toBe('Open a dashboard to see its tabs and folders.');
    screen.getByRole('button', { name: 'Add' }).click();
    await screen.findByText('Choose where it goes: open a dashboard and click a tab or folder.');

    // The other dashboard is there to choose, and the tile goes to it.
    await fireEvent.click(tree.getByRole('button', { name: 'Expand' }));
    await fireEvent.click(tree.getByText('Main'));
    screen.getByRole('button', { name: 'Add' }).click();
    await waitFor(() => expect(api.saveDashboard).toHaveBeenCalled(), { timeout: 4000 });
    expect(vi.mocked(api.saveDashboard).mock.calls[0][0]).toBe('a');
  });
});

// Tenet 12: a tile Add to HOPS puts into this tab's unsaved changes is shown where it lands, the way a
// tile added in the editor is: the reveal for it waits for the dashboard the page goes back to.
describe('Add to HOPS into this tab\'s unsaved changes', () => {
  afterEach(() => {
    revealRequest.set(null);
    resetEditSessionForTests();
  });

  // Task 8.62 (owner, 2026-12-29): nothing need be changed yet on the dashboard being edited, so the note names no unsaved changes.
  it('says beforehand that it adds to the dashboard you are editing, and what keeps the tile', async () => {
    config.set(whole());
    begin('a');
    render(AddPage);
    await screen.findByRole('form', { name: 'Add to HOPS' });
    expect(screen.getByRole('note').textContent).toBe('Adds to "Home", which you are editing. Click Save there to keep it.');
  });

  it('asks the dashboard it goes back to to show the new tile, named as a new tile', async () => {
    config.set(whole());
    begin('a');
    render(AddPage);
    await screen.findByRole('form', { name: 'Add to HOPS' });
    await waitFor(() => expect((screen.getByLabelText('Name') as HTMLInputElement).value).toBe('Example'));
    screen.getByRole('button', { name: 'Add' }).click();
    await waitFor(() => expect(get(session)!.draft.tabs[0].items).toHaveLength(1), { timeout: 4000 });
    const id = get(session)!.draft.tabs[0].items[0].id;
    expect(get(revealRequest)).toMatchObject({ dashboardId: 'a', tabId: 't', folderIds: [], tileId: id, mark: 'copies', called: 'the new tile' });
    expect(api.saveDashboard).not.toHaveBeenCalled();
  });

  // Task 8.74 (owner, 2026-12-29): the dashboard refuses the tile. The reason is in the message at the bottom of the screen, which goes
  // by itself; what stays on the page names the dashboard, never "your unsaved changes" there may not be.
  const messages = () => get(toast).map((t) => t.message);
  const full = () => {
    const c = whole();
    const items = Array.from({ length: MAX_DASHBOARD_NODES }, (_, i) => ({ id: `n${i}`, kind: 'link', name: `Tile ${i}`, placement: { x: 0, y: i }, link: { statusCheck: false, url: 'http://192.168.1.10' } }));
    (c.dashboards[0].tabs![0] as unknown as { items: unknown[] }).items = items;
    return c;
  };
  it.each([
    ['the dashboard is full', full, () => null, /^That would make 5,001 tiles and folders on this dashboard; a dashboard holds at most 5,000\.$/],
    ['HOPS is busy with it', whole, () => holdBusy('Moving the tile…'), /^Moving the tile… Wait for it to finish, then try again\.$/]
  ])('says that the tile was not added to that dashboard, and what to do, when %s', async (_, doc, hold, why) => {
    config.set(doc());
    begin('a');
    const release = hold();
    const before = get(session)!.draft;
    try {
      render(AddPage);
      await screen.findByRole('form', { name: 'Add to HOPS' });
      await waitFor(() => expect((screen.getByLabelText('Name') as HTMLInputElement).value).toBe('Example'));
      screen.getByRole('button', { name: 'Add' }).click();
      await waitFor(() =>
        expect(document.querySelector('#add-error')?.textContent).toBe(
          'The tile was not added to "Home". The message at the bottom of the screen says why (click Add to see it again). Put that right, or choose another place for the tile.'
        )
      );
      expect(messages().some((m) => why.test(m)), messages().join(' | ')).toBe(true);
      expect(get(session)!.draft).toBe(before);
    } finally {
      release?.();
    }
  });
});


// A refusal of HOPS's own is said as it is; the program's own text never is (it goes to the browser's console).
describe('Add to HOPS when the tile can\'t be placed', () => {
  afterEach(() => {
    placing.error = null;
    resetEditSessionForTests();
    vi.restoreAllMocks();
  });
  it.each([
    ['saved straight away', false],
    ['into this tab\'s unsaved changes', true]
  ])('%s', async (_, editing) => {
    const log = vi.spyOn(console, 'error').mockImplementation(() => {});
    config.set(whole());
    if (editing) begin('a');
    render(AddPage);
    await screen.findByRole('form', { name: 'Add to HOPS' });
    await waitFor(() => expect((screen.getByLabelText('Name') as HTMLInputElement).value).toBe('Example'));
    const said = () => document.querySelector('#add-error')?.textContent;
    placing.error = new TypeError("Cannot read properties of undefined (reading 'x')");
    screen.getByRole('button', { name: 'Add' }).click();
    await waitFor(() => expect(said()).toBe("That tile can't be added."));
    expect(log.mock.calls.flat().map(String).join(' ')).toContain('Cannot read properties');
    placing.error = new TreeOpError('That tab no longer exists.');
    screen.getByRole('button', { name: 'Add' }).click();
    await waitFor(() => expect(said()).toBe('That tab no longer exists.'));
    expect(api.saveDashboard).not.toHaveBeenCalled();
  });
});

// The place it adds to reads "dashboard › tab" with a space each side of the › (controller, review r18 round: a
// place line lost its space after the ›; Svelte drops the space at the start of an {#if}).
describe('Add to HOPS says where it adds', () => {
  it('with a space each side of the ›', async () => {
    config.set(whole());
    render(AddPage);
    await screen.findByRole('form', { name: 'Add to HOPS' });
    await waitFor(() => expect(document.querySelector('#add-where-hint')?.textContent).toContain('Adds to "Home › Main".'));
    everyLine('Add to HOPS, where it adds', document.querySelector('#add-where-hint')?.textContent?.trim() ?? '');
  });
});
