import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';
import { tick } from 'svelte';
import { get } from 'svelte/store';

vi.mock('#lib/utils/api.ts', async () => ({
  ...(await vi.importActual<object>('#lib/utils/api.ts')),
  lookupAddress: vi.fn(),
  addFoundIcon: vi.fn()
}));
vi.mock('#lib/stores/editSession.ts', async () => ({
  ...(await vi.importActual<object>('#lib/stores/editSession.ts')),
  addPictureEntry: vi.fn()
}));

import * as api from '#lib/utils/api.ts';
import { withHttpStatus } from '#lib/utils/api.ts';
import { ANSWER_CUT_OFF, HopsUnreachableError, SIGNED_OUT_TEXT } from '#lib/utils/errors.ts';
import EntryEditModal from './EntryEditModal.svelte';
import EditorDialogs from '#lib/components/editor/EditorDialogs.svelte';
import { draft, home, nodeIn, resetEditor, setLayout, startSession } from '#lib/components/editor/editorTestKit.ts';
import { editorDialog } from '#lib/editor/editorUi.ts';
import { editMode } from '#lib/stores/editMode.ts';
import { FOUND_ICON_NOTE, ICON_NONE_USABLE, PAGE_ICON_NOT_FOR_ROW } from '#lib/utils/addressLookup.ts';
import * as editSession from '#lib/stores/editSession.ts';
import type { PictureEntry } from '#lib/generated/wire.ts';
import type { TileItem } from '#lib/types/index.ts';

// Batch T part 2: leaving the Address fills in Name and Icon (never over the admin's), and says so.
const blank: TileItem = { id: '', name: '', link: { url: '', statusCheck: false }, icon: '', size: 'medium' } as TileItem;
const lookup = vi.mocked(api.lookupAddress);

function open(e: TileItem = blank) {
  const onSave = vi.fn();
  render(EntryEditModal, { entry: e, onSave, onCancel: vi.fn() });
  return { onSave };
}
const address = () => screen.getByLabelText('Address *') as HTMLInputElement;
const name = () => screen.getByLabelText('Name *') as HTMLInputElement;
const status = () => screen.getByTestId('url-lookup').textContent ?? '';

async function typeAddress(v: string) {
  await fireEvent.input(address(), { target: { value: v } });
  await fireEvent.blur(address());
}

describe('EntryEditModal address lookup', () => {
  beforeEach(() => {
    editMode.set(true);
    lookup.mockReset();
  });
  afterEach(() => editMode.set(false));

  it('a new tile: leaving the Address fills in Name and Icon and says so', async () => {
    lookup.mockResolvedValue({ host: 'pi.lan', reached: true, name: 'Pi-hole', nameSource: 'app', app: 'Pi-hole', iconUrl: '/api/icons/dashboard/pi-hole.svg', iconRef: 'app:pi-hole' });
    const { onSave } = open();
    await tick();
    await typeAddress('http://pi.lan/admin/');
    expect(lookup).toHaveBeenCalledWith('http://pi.lan/admin/');
    await waitFor(() => expect(status()).toBe('Name and icon filled in from pi.lan'));
    expect(name().value).toBe('Pi-hole');
    // A packaged icon says what it is (not "Custom uploaded icon").
    expect(screen.getByTestId('icon-summary-text').textContent).toMatch(/Dashboard icon: pi-hole/i);
    // Leaving it again unchanged does not look it up again.
    await fireEvent.blur(address());
    expect(lookup).toHaveBeenCalledTimes(1);
    await fireEvent.click(screen.getByRole('button', { name: /^Create/ }));
    const out = onSave.mock.calls[0][0] as TileItem;
    expect(out.name).toBe('Pi-hole');
    // The app's icon is held as its key (phase 3.2b step 12).
    expect(out.icon).toBe('app:pi-hole');
    expect(out).not.toHaveProperty('iconUrl');
  });

  it('shows "Looking up…" while it runs', async () => {
    let resolve!: (v: unknown) => void;
    lookup.mockReturnValue(new Promise((r) => { resolve = r; }) as never);
    open();
    await tick();
    await typeAddress('http://nas.lan/');
    expect(status()).toBe('Looking up…');
    resolve({ host: 'nas.lan', reached: true, name: 'My NAS', nameSource: 'title' });
    await waitFor(() => expect(status()).toBe('Name filled in from the page title'));
  });

  it('a typed name is never overwritten', async () => {
    lookup.mockResolvedValue({ host: 'nas.lan', reached: true, name: 'My NAS', nameSource: 'title' });
    open();
    await tick();
    await fireEvent.input(name(), { target: { value: 'Storage' } });
    await typeAddress('http://nas.lan/');
    await waitFor(() => expect(status()).toContain('your name was kept'));
    expect(name().value).toBe('Storage');
  });

  it("an existing tile: opening it does not look up; changing the address does, keeping the tile's name", async () => {
    lookup.mockResolvedValue({ host: 'new.lan', reached: true, name: 'New', nameSource: 'title' });
    open({ ...blank, id: 'e1', name: 'Router', link: { url: 'http://old.lan/', statusCheck: false }, icon: 'mdi:router' });
    await tick();
    await fireEvent.blur(address());
    expect(lookup).not.toHaveBeenCalled();
    await typeAddress('http://new.lan/');
    await waitFor(() => expect(lookup).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(status()).toContain('your name was kept'));
    expect(name().value).toBe('Router');
  });

  it("couldn't reach is said, and nothing is filled", async () => {
    lookup.mockResolvedValue({ host: 'nas.lan', reached: false, error: 'no answer within 5 seconds' });
    open();
    await tick();
    await typeAddress('http://nas.lan/');
    await waitFor(() => expect(status()).toBe("Couldn't reach nas.lan — fill in the name and icon yourself. (no answer within 5 seconds)"));
    expect(name().value).toBe('');
  });

  it('a failed request is said (not as an unreachable address) and can be retried', async () => {
    lookup.mockRejectedValueOnce(new Error('Too many address lookups in the last minute.'));
    open();
    await tick();
    await typeAddress('http://nas.lan/');
    await waitFor(() => expect(status()).toBe("Couldn't look up nas.lan: Too many address lookups in the last minute."));
    lookup.mockResolvedValueOnce({ host: 'nas.lan', reached: true, name: 'Nas', nameSource: 'host' });
    await fireEvent.blur(address());
    await waitFor(() => expect(status()).toBe("Reached nas.lan but didn't recognise it — name filled in from its host name"));
  });

  it('Enter in a changed Address looks it up instead of saving', async () => {
    lookup.mockResolvedValue({ host: 'nas.lan', reached: true, name: 'Nas', nameSource: 'host' });
    const { onSave } = open();
    await tick();
    await fireEvent.input(address(), { target: { value: 'http://nas.lan/' } });
    await fireEvent.keyDown(address(), { key: 'Enter' });
    expect(lookup).toHaveBeenCalledTimes(1);
    expect(onSave).not.toHaveBeenCalled();
  });

  it('a non-http address (or SSH and note tiles) is never looked up', async () => {
    open();
    await tick();
    await typeAddress('mailto:me@example.com');
    expect(lookup).not.toHaveBeenCalled();
    expect(status()).toBe('');
  });

  it('the status line is always rendered (a live region), empty until a lookup', async () => {
    open();
    await tick();
    const line = screen.getByTestId('url-lookup');
    expect(line.getAttribute('role')).toBe('status');
    expect(getComputedStyle(line).display).not.toBe('none');
  });

  it('failures use the warning colour; success does not', async () => {
    lookup.mockResolvedValueOnce({ host: 'nas.lan', reached: false, error: 'no answer within 5 seconds' });
    open();
    await tick();
    await typeAddress('http://nas.lan/');
    await waitFor(() => expect(status()).toContain("Couldn't reach"));
    expect(screen.getByTestId('url-lookup').classList.contains('failed')).toBe(true);
    lookup.mockRejectedValueOnce(new Error('Too many'));
    await typeAddress('http://nas2.lan/');
    await waitFor(() => expect(status()).toContain("Couldn't look up"));
    expect(screen.getByTestId('url-lookup').classList.contains('failed')).toBe(true);
    lookup.mockResolvedValueOnce({ host: 'nas3.lan', reached: true, name: 'Nas3', nameSource: 'host' });
    await typeAddress('http://nas3.lan/');
    await waitFor(() => expect(status()).toContain('Reached nas3.lan'));
    expect(screen.getByTestId('url-lookup').classList.contains('failed')).toBe(false);
  });

  it('an answer for an address that has since been changed is dropped (nothing filled, the line cleared)', async () => {
    let resolve!: (v: unknown) => void;
    lookup.mockReturnValueOnce(new Promise((r) => { resolve = r; }) as never);
    open();
    await tick();
    await typeAddress('http://old.lan/');
    expect(status()).toBe('Looking up…');
    await fireEvent.input(address(), { target: { value: 'http://new.lan/' } }); // typing, not left yet
    resolve({ host: 'old.lan', reached: true, name: 'Old', nameSource: 'title' });
    await waitFor(() => expect(status()).toBe(''));
    expect(name().value).toBe('');
    // Leaving the field now looks up the new address.
    lookup.mockResolvedValueOnce({ host: 'new.lan', reached: true, name: 'New', nameSource: 'title' });
    await fireEvent.blur(address());
    await waitFor(() => expect(name().value).toBe('New'));
  });

  it('an answer that arrives after the tile became a note is dropped', async () => {
    let resolve!: (v: unknown) => void;
    lookup.mockReturnValueOnce(new Promise((r) => { resolve = r; }) as never);
    open();
    await tick();
    await typeAddress('http://old.lan/');
    await fireEvent.change(screen.getByLabelText('Tile type'), { target: { value: 'note' } });
    resolve({ host: 'old.lan', reached: true, name: 'Old', nameSource: 'title' });
    await tick();
    await tick();
    expect(name().value).toBe('');
  });

  it('a bare address gets https:// and the lookup runs', async () => {
    lookup.mockResolvedValue({ host: 'nas.example.lan', reached: true, name: 'My NAS', nameSource: 'title' });
    open();
    await tick();
    await typeAddress('nas.example.lan');
    // Shown in the field, so the admin sees the change.
    expect(address().value).toBe('https://nas.example.lan');
    expect(lookup).toHaveBeenCalledWith('https://nas.example.lan');
    await waitFor(() => expect(name().value).toBe('My NAS'));
    expect(status()).toBe('Name filled in from the page title');
    // Enter does the same as leaving the field.
    lookup.mockClear();
    await fireEvent.input(address(), { target: { value: 'pi.example.lan/admin' } });
    await fireEvent.keyDown(address(), { key: 'Enter' });
    expect(address().value).toBe('https://pi.example.lan/admin');
    expect(lookup).toHaveBeenCalledWith('https://pi.example.lan/admin');
  });

  it('a bare address whose lookup fails: the failure is said', async () => {
    lookup.mockRejectedValue(new Error('offline'));
    open();
    await tick();
    await typeAddress('gone.invalid');
    expect(address().value).toBe('https://gone.invalid');
    await waitFor(() => expect(status()).not.toBe('Looking up…'));
    expect(status()).not.toBe('');
  });

  it('an address with a scheme is left as typed', async () => {
    lookup.mockResolvedValue({ host: 'nas.example.lan', reached: true, name: 'NAS', nameSource: 'title' });
    open();
    await tick();
    for (const v of ['http://nas.example.lan/', 'ssh://nas.example.lan', 'javascript:alert(1)', '']) {
      await typeAddress(v);
      expect(address().value).toBe(v);
    }
    // Whitespace only: nothing is put in front of it.
    await typeAddress('   ');
    expect(address().value.trim()).toBe('');
    // Only the http one is looked up; the others are judged by the field's own check.
    expect(lookup).toHaveBeenCalledTimes(1);
    expect(lookup).toHaveBeenCalledWith('http://nas.example.lan/');
  });

  it('a scheme typed without its colon is left as typed, and the field says the colon is missing', async () => {
    open();
    await tick();
    await typeAddress('http//192.0.2.1');
    expect(address().value).toBe('http//192.0.2.1');
    expect(lookup).not.toHaveBeenCalled();
    expect(screen.getByRole('alert').textContent).toMatch(/colon is missing/);
  });

  it('host:port gets https://', async () => {
    lookup.mockResolvedValue({ host: 'nas.example.lan', reached: true, name: 'NAS', nameSource: 'title' });
    open();
    await tick();
    await typeAddress('nas.example.lan:5000');
    expect(address().value).toBe('https://nas.example.lan:5000');
    expect(lookup).toHaveBeenLastCalledWith('https://nas.example.lan:5000');
    await typeAddress('localhost:8080/admin');
    expect(address().value).toBe('https://localhost:8080/admin');
    expect(lookup).toHaveBeenLastCalledWith('https://localhost:8080/admin');
  });
});

// Phase 3.4 (the R3.2b step 12 carry-over, controller ruling 2026-12-01): a page's own icon is offered again, shown
// as it will be used, and saved as one of your icons only when the tile is saved (a cancelled dialog saves nothing).
// The tile holds the answer's pointer (`yours:<id>`), and the answer's entry is added to the draft's icons as sent.
describe("EntryEditModal and the page's own icon", () => {
  const fav = 'data:image/png;base64,iVBORw0KGgoAAAANSUhEUg==';
  const saveFound = vi.mocked(api.addFoundIcon);
  const addEntry = vi.mocked(editSession.addPictureEntry);
  const entry: PictureEntry = { ref: 'yours:7', name: 'Plain box', address: '/pictures/7.png' } as PictureEntry;
  beforeEach(() => {
    editMode.set(true);
    lookup.mockReset();
    saveFound.mockReset();
    addEntry.mockReset();
    lookup.mockResolvedValue({ host: 'box.lan', reached: true, name: 'Plain box', nameSource: 'title', iconUrl: fav, iconSource: 'page' });
  });
  afterEach(() => editMode.set(false));

  /** Edit icon, a set icon's name typed ('' clears it), Save. */
  async function typeIcon(v: string) {
    await fireEvent.click(screen.getByRole('button', { name: /Edit icon|Choose an icon/ }));
    const dlg = await screen.findByRole('dialog', { name: 'Edit icon' });
    await fireEvent.input(within(dlg).getByRole('combobox'), { target: { value: v } });
    await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Edit icon' })).toBeNull());
  }

  it("is shown as the page's own icon, then saved as one of your icons on save; the tile holds its pointer", async () => {
    saveFound.mockResolvedValue({ entry, reused: false, notice: '' } as never);
    const { onSave } = open();
    await tick();
    await typeAddress('http://box.lan/');
    await waitFor(() => expect(screen.getByTestId('icon-summary-text').textContent).toContain("The page's own icon"));
    expect(screen.getByTestId('found-icon-note').textContent).toBe('Added to Discovered in Settings › Icons when the tile is saved, and the tile uses it from there.');
    expect(status()).toBe(`Name filled in from the page title; icon: ${FOUND_ICON_NOTE}`);
    expect(saveFound).not.toHaveBeenCalled();
    await fireEvent.click(screen.getByRole('button', { name: /^Create/ }));
    await waitFor(() => expect(onSave).toHaveBeenCalled());
    expect(saveFound).toHaveBeenCalledWith(fav, 'Plain box');
    const out = onSave.mock.calls[0][0] as TileItem;
    expect(out.icon).toBe('yours:7');
    expect(JSON.stringify(out)).not.toContain(fav);
    expect(addEntry).toHaveBeenCalledWith('icons', entry);
  });

  // Task 9.30, A30-4: the address corrected to a site with no icon: the tile kept the first site's picture.
  it('the address corrected to a site with no icon: the first icon goes, the line says to pick one, and none is saved', async () => {
    const { onSave } = open();
    await tick();
    await typeAddress('http://box.lan/');
    await waitFor(() => expect(screen.getByTestId('icon-summary-text').textContent).toContain("The page's own icon"));
    lookup.mockResolvedValue({ host: 'printer.lan', reached: true, name: 'Printer', nameSource: 'title', iconProblem: 'unfetched' });
    await typeAddress('http://printer.lan/');
    await waitFor(() => expect(status()).toBe(`Name filled in from the page title. ${ICON_NONE_USABLE}`));
    expect(screen.queryByTestId('found-icon-note')).toBeNull();
    // An app's icon HOPS filled in goes the same way.
    lookup.mockResolvedValue({ host: 'pi.lan', reached: true, name: 'Pi-hole', nameSource: 'app', app: 'Pi-hole', iconUrl: '/api/icons/dashboard/pi-hole.svg', iconRef: 'app:pi-hole' });
    await typeAddress('http://pi.lan/');
    await waitFor(() => expect(screen.getByTestId('icon-summary-text').textContent).toMatch(/pi-hole/i));
    lookup.mockResolvedValue({ host: 'printer.lan', reached: true, name: 'Printer', nameSource: 'title' });
    await typeAddress('http://printer.lan/');
    await waitFor(() => expect(status()).toBe(`Name filled in from the page title. ${ICON_NONE_USABLE}`));
    expect(screen.getByTestId('icon-summary-text').textContent).not.toMatch(/pi-hole/i);
    await fireEvent.click(screen.getByRole('button', { name: /^Create/ }));
    await waitFor(() => expect(onSave).toHaveBeenCalled());
    expect((onSave.mock.calls[0][0] as TileItem).icon ?? '').toBe('');
    expect(saveFound).not.toHaveBeenCalled();
  });

  // Task 9.28, R30-2 (A30-4's rarer path): what is held is the page's own icon of the address there now, whichever icon
  // the tile showed when the address was corrected.
  it.each([
    ['your own icon chosen, the address corrected, your icon cleared', async () => typeIcon('mdi:server'), async () => typeIcon('')],
    ['No icon chosen, the address corrected, an icon of yours chosen and cleared',
      async () => { await fireEvent.click(screen.getByRole('button', { name: 'No icon' })); },
      async () => { await typeIcon('mdi:server'); await typeIcon(''); }]
  ])("%s: the first address's icon isn't back, and isn't saved", async (_what, choose, clear) => {
    const { onSave } = open();
    await tick();
    await typeAddress('http://box.lan/');
    await waitFor(() => expect(screen.getByTestId('icon-summary-text').textContent).toContain("The page's own icon"));
    await choose();
    lookup.mockResolvedValue({ host: 'printer.lan', reached: true, name: 'Printer', nameSource: 'title' });
    await typeAddress('http://printer.lan/');
    await waitFor(() => expect(name().value).toBe('Printer'));
    await clear();
    expect(screen.getByTestId('icon-summary-text').textContent).not.toContain("The page's own icon");
    expect(screen.queryByTestId('found-icon-note')).toBeNull();
    await fireEvent.click(screen.getByRole('button', { name: /^Create/ }));
    await waitFor(() => expect(onSave).toHaveBeenCalled());
    expect(saveFound).not.toHaveBeenCalled();
    expect((onSave.mock.calls[0][0] as TileItem).icon ?? '').toBe('');
  });

  // F11: another icon is the way out only when the icon is the trouble (the test below).
  it.each([
    ["HOPS can't be reached", () => new HopsUnreachableError(), "Not saved: HOPS couldn't be reached. Save again once HOPS answers."],
    ['signed out meanwhile', () => new Error(SIGNED_OUT_TEXT), 'Not saved: You were signed out. Sign in and save again.'],
    ["HOPS couldn't write it", () => withHttpStatus(new Error("Couldn't add the icon: the disk is full."), 500), "Not saved: Couldn't add the icon: the disk is full. Save again."],
    ['the answer was cut off', () => new Error(ANSWER_CUT_OFF), "Not saved: HOPS's answer was cut off before it all arrived. Save again."]
  ])('%s while the icon is saved: what to do about that, and nothing about the icon', async (_what, why, words) => {
    saveFound.mockRejectedValue(why());
    const { onSave } = open();
    await tick();
    await typeAddress('http://box.lan/');
    await waitFor(() => expect(screen.getByTestId('icon-summary-text').textContent).toContain("The page's own icon"));
    await fireEvent.click(screen.getByRole('button', { name: /^Create/ }));
    await waitFor(() => expect(screen.getByTestId('entry-save-error').textContent?.trim()).toBe(words));
    expect(onSave).not.toHaveBeenCalled();
  });

  it('a save that fails is said in the dialog, which stays open; nothing is saved', async () => {
    saveFound.mockRejectedValue(new Error("The picture can't be used: it can't be decoded as an image"));
    const { onSave } = open();
    await tick();
    await typeAddress('http://box.lan/');
    await waitFor(() => expect(screen.getByTestId('icon-summary-text').textContent).toContain("The page's own icon"));
    await fireEvent.click(screen.getByRole('button', { name: /^Create/ }));
    await waitFor(() => expect(screen.getByTestId('entry-save-error').textContent).toContain("can't be decoded as an image"));
    expect(screen.getByTestId('entry-save-error').textContent).toContain('Choose another icon, or No icon, and save again.');
    expect(onSave).not.toHaveBeenCalled();
    expect(addEntry).not.toHaveBeenCalled();
  });

  // While Save waits for HOPS to add the icon (a backup comes first) the dialog is held (Task 9.24, R24-1): it said
  // nothing, Cancel didn't cancel, and the save then landed on whichever tile was open by then.
  const waiting = () => {
    let answer: (v: unknown) => void = () => {};
    let fail: (e: Error) => void = () => {};
    saveFound.mockReturnValue(new Promise((res, rej) => { answer = res; fail = rej; }) as never);
    return { answer: () => answer({ entry, reused: false, notice: '' }), fail: (e: Error) => fail(e) };
  };
  const button = (n: RegExp) => screen.getByRole('button', { name: n }) as HTMLButtonElement;
  const held = () => {
    const f = document.getElementById('entry-edit-form') as HTMLFormElement & { inert?: boolean };
    return f.hasAttribute('inert') || f.inert === true; // (jsdom keeps only the property)
  };
  /** Every way to close a dialog, while it is open: Cancel, the ×, Escape and a click outside it. */
  const tryToClose = async () => {
    const at = (sel: string) => document.querySelector<HTMLElement>(sel);
    for (const go of [
      () => at('.modal-footer [data-action="cancel"]')?.click(),
      () => screen.queryByRole('button', { name: /^Close/ })?.click(),
      () => at('#entry-edit-form')?.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true })),
      () => at('.modal-backdrop')?.click()
    ]) { go(); await tick(); }
  };

  it('while HOPS adds the icon: Save says so, nothing can be typed or clicked, and it does not close', async () => {
    const hops = waiting();
    const onSave = vi.fn(), onCancel = vi.fn(), onDelete = vi.fn(), onDuplicate = vi.fn();
    render(EntryEditModal, { entry: { ...blank, id: 'e1', name: 'A' }, onSave, onCancel, onDelete, onDuplicate });
    await tick();
    await typeAddress('http://box.lan/');
    await waitFor(() => expect(screen.getByTestId('icon-summary-text').textContent).toContain("The page's own icon"));
    expect(held()).toBe(false);
    await fireEvent.click(button(/^Save/));
    await waitFor(() => expect(saveFound).toHaveBeenCalledTimes(1));
    expect(button(/^Saving…/).getAttribute('aria-busy')).toBe('true');
    expect(held()).toBe(true);
    for (const n of [/^Cancel/, /^Delete/, /^Duplicate/]) expect(button(n).disabled, String(n)).toBe(true);
    await tryToClose();
    expect(onCancel).not.toHaveBeenCalled();
    hops.answer();
    await waitFor(() => expect(onSave).toHaveBeenCalledTimes(1));
    expect((onSave.mock.calls[0][0] as TileItem).icon).toBe('yours:7');
  });

  it('HOPS could not add it: the form can be used again, and Cancel cancels', async () => {
    const hops = waiting();
    const onSave = vi.fn(), onCancel = vi.fn();
    render(EntryEditModal, { entry: blank, onSave, onCancel });
    await tick();
    await typeAddress('http://box.lan/');
    await waitFor(() => expect(screen.getByTestId('icon-summary-text').textContent).toContain("The page's own icon"));
    await fireEvent.click(button(/^Create/));
    await waitFor(() => expect(button(/^Creating…/).disabled).toBe(true));
    hops.fail(new Error("The picture can't be used: it can't be decoded as an image"));
    await waitFor(() => expect(screen.getByTestId('entry-save-error').textContent).toContain('Not saved:'));
    expect(held()).toBe(false);
    expect(button(/^Create/).disabled).toBe(false);
    await fireEvent.click(button(/^Cancel/));
    expect(onCancel).toHaveBeenCalledTimes(1);
    expect(onSave).not.toHaveBeenCalled();
  });

  it("a tile saved while HOPS adds its icon never lands on the tile opened next: that one's draft is its own", async () => {
    resetEditor();
    setLayout();
    startSession();
    const hops = waiting();
    render(EditorDialogs, { tabId: 't1' });
    editorDialog.set({ kind: 'tile', id: 'a' });
    await tick();
    await fireEvent.input(name(), { target: { value: 'Box' } });
    await typeAddress('http://box.lan/');
    await waitFor(() => expect(screen.getByTestId('icon-summary-text').textContent).toContain("The page's own icon"));
    await fireEvent.click(button(/^Save/));
    await waitFor(() => expect(saveFound).toHaveBeenCalled());
    await tryToClose();
    if (get(editorDialog) === null) { // it closed: the next tile is opened
      editorDialog.set({ kind: 'tile', id: 'b' });
      await tick();
    }
    hops.answer();
    await waitFor(() => expect(get(editorDialog)).toBeNull());
    expect(nodeIn(draft(), 'b')).toEqual(nodeIn(home(), 'b'));
    expect(nodeIn(draft(), 'a')).toMatchObject({ name: 'Box', icon: 'yours:7', link: { url: 'http://box.lan/' } });
    resetEditor();
  });

  // R38-1: the browser's Back (or editing ending by itself) closes the dialog all the same, whatever holds it.
  it('the dialog closed under the wait (the browser\'s Back), and another tile opened: the answer changes neither tile', async () => {
    resetEditor();
    setLayout();
    startSession();
    const hops = waiting();
    render(EditorDialogs, { tabId: 't1' });
    editorDialog.set({ kind: 'tile', id: 'a' });
    await tick();
    await fireEvent.input(name(), { target: { value: 'Box' } });
    await typeAddress('http://box.lan/');
    await waitFor(() => expect(screen.getByTestId('icon-summary-text').textContent).toContain("The page's own icon"));
    await fireEvent.click(button(/^Save/));
    await waitFor(() => expect(saveFound).toHaveBeenCalled());
    editorDialog.set(null);
    await tick();
    editorDialog.set({ kind: 'tile', id: 'b' });
    await tick();
    hops.answer();
    await new Promise((r) => setTimeout(r, 0));
    expect(nodeIn(draft(), 'b')).toEqual(nodeIn(home(), 'b'));
    expect(nodeIn(draft(), 'a')).toEqual(nodeIn(home(), 'a'));
    expect(get(editorDialog)).toEqual({ kind: 'tile', id: 'b' });
    resetEditor();
  });

  it('a cancelled dialog saves nothing', async () => {
    const onCancel = vi.fn();
    render(EntryEditModal, { entry: blank, onSave: vi.fn(), onCancel });
    await tick();
    await typeAddress('http://box.lan/');
    await waitFor(() => expect(screen.getByTestId('icon-summary-text').textContent).toContain("The page's own icon"));
    await fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(saveFound).not.toHaveBeenCalled();
  });

  it('No icon instead: nothing is saved, and the tile has no icon', async () => {
    const { onSave } = open();
    await tick();
    await typeAddress('http://box.lan/');
    await waitFor(() => expect(screen.getByTestId('icon-summary-text').textContent).toContain("The page's own icon"));
    await fireEvent.click(screen.getByRole('button', { name: 'No icon' }));
    expect(screen.queryByTestId('found-icon-note')).toBeNull();
    await fireEvent.click(screen.getByRole('button', { name: /^Create/ }));
    await waitFor(() => expect(onSave).toHaveBeenCalled());
    expect(saveFound).not.toHaveBeenCalled();
    expect((onSave.mock.calls[0][0] as TileItem).icon).toBe('none');
  });

  // R3.7b (b17 owed): a Discovery row's Edit… (forRow) never takes a looked-up page's own picture, so it never says
  // the picture is added to Discovered when the tile is saved; it says to pick an icon instead.
  it("a Discovery row's Edit…: the page's own icon isn't offered, and the line says to pick one", async () => {
    const onSave = vi.fn();
    render(EntryEditModal, { entry: { ...blank, link: { url: 'http://192.0.2.10/', statusCheck: false } } as TileItem,
      forRow: true, onSave, onCancel: vi.fn() });
    await tick();
    await typeAddress('http://box.lan/');
    await waitFor(() => expect(status()).toBe(`Name filled in from the page title. ${PAGE_ICON_NOT_FOR_ROW}`));
    expect(status()).not.toContain('Discovered');
    expect(screen.queryByTestId('found-icon-note')).toBeNull();
    expect(screen.getByTestId('icon-summary-text').textContent).not.toContain("The page's own icon");
    await fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
    await waitFor(() => expect(onSave).toHaveBeenCalled());
    expect(saveFound).not.toHaveBeenCalled();
    expect(JSON.stringify(onSave.mock.calls[0][0])).not.toContain(fav);
  });
});
