import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, fireEvent, within, cleanup } from '@testing-library/svelte';
import { tick } from 'svelte';
import EntryEditModal from './EntryEditModal.svelte';
import { editMode } from '#lib/stores/editMode.ts';
import type { TileItem } from '#lib/types/index.ts';
import { config } from '#lib/stores/config.ts';

const entry: TileItem = {
  id: 'e1', kind: 'link', name: 'Plain', link: { url: 'http://x.test', statusCheck: false }, icon: 'mdi:lan', size: 'medium'
};

function open(e: TileItem = entry) {
  const onSave = vi.fn();
  const onCancel = vi.fn();
  render(EntryEditModal, { entry: e, onSave, onCancel });
  return { onSave, onCancel };
}
const slider = (name: RegExp) => screen.getByRole('slider', { name }) as HTMLInputElement;
const save = () => fireEvent.click(screen.getByRole('button', { name: /^Save/ }));

// Three opacity sliders, saved with the dialog (staged until Save).
describe('EntryEditModal opacity sliders', () => {
  beforeEach(() => editMode.set(true));
  afterEach(() => editMode.set(false));

  it('has "Background opacity", "Text opacity" and "Icon opacity" sliders with their defaults', async () => {
    open();
    await tick();
    expect(slider(/^Background opacity/).value).toBe('95');
    expect(slider(/^Text opacity/).value).toBe('100');
    expect(slider(/^Icon opacity/).value).toBe('100');
    expect(screen.queryByRole('slider', { name: /^Opacity/ })).toBeNull();
  });

  it('shows stored values, clamped', async () => {
    open({ ...entry, opacity: 0.2, textOpacity: 2, iconOpacity: 0.5 });
    await tick();
    expect(slider(/^Background opacity/).value).toBe('20');
    expect(slider(/^Text opacity/).value).toBe('100');
    expect(slider(/^Icon opacity/).value).toBe('50');
  });

  it('a moved slider is written on Save only; untouched ones write nothing', async () => {
    const { onSave } = open();
    await tick();
    await fireEvent.input(slider(/^Text opacity/), { target: { value: '40' } });
    await fireEvent.input(slider(/^Background opacity/), { target: { value: '20' } });
    expect(onSave).not.toHaveBeenCalled();
    await save();
    expect(onSave).toHaveBeenCalledTimes(1);
    const out = onSave.mock.calls[0][0] as TileItem;
    expect(out.textOpacity).toBe(0.4);
    expect(out.opacity).toBe(0.2);
    expect(out).not.toHaveProperty('iconOpacity');
  });

  it('Reset clears a field back to its default (stored as unset)', async () => {
    const { onSave } = open({ ...entry, iconOpacity: 0.3 });
    await tick();
    const group = slider(/^Icon opacity/).closest('[data-range-field]') as HTMLElement;
    await fireEvent.click(group.querySelector('[data-action="reset"]')!);
    expect(slider(/^Icon opacity/).value).toBe('100');
    await save();
    expect((onSave.mock.calls[0][0] as TileItem).iconOpacity).toBeUndefined();
  });
});

// Size sets the space the tile takes on a tab; the dialog shows the tile's own size,
// one slider over the five sizes (no "Custom").
describe('EntryEditModal Size', () => {
  beforeEach(() => editMode.set(true));
  afterEach(() => editMode.set(false));
  const sizeSelect = () => screen.getByRole('slider', { name: /^Size/ }) as HTMLInputElement;
  const setSize = (i: number) => fireEvent.input(sizeSelect(), { target: { value: String(i) } });

  function openSized(size: 'small' | 'smallplus' | 'medium' | 'mediumplus' | 'large' | undefined, checkSize = vi.fn(() => null as string | null)) {
    const onSave = vi.fn();
    render(EntryEditModal, { entry: { ...entry, size } as TileItem, onSave, onCancel: vi.fn(), checkSize });
    return { onSave, checkSize };
  }

  it('shows the stored size on a five-stop slider', async () => {
    openSized('large');
    await tick();
    expect(sizeSelect().value).toBe('4');
    expect(sizeSelect().getAttribute('aria-valuetext')).toBe('Large');
    expect([sizeSelect().min, sizeSelect().max]).toEqual(['0', '4']);
    expect(screen.queryByRole('option', { name: 'Custom' })).toBeNull();
  });

  it('tile dialog saves smallplus', async () => {
    const { onSave, checkSize } = openSized('medium');
    await tick();
    await setSize(1);
    expect(checkSize).toHaveBeenCalledWith('smallplus');
    expect(sizeSelect().getAttribute('aria-valuetext')).toBe('Small+');
    await save();
    expect(onSave.mock.calls[0][1]).toEqual({ size: 'smallplus' });
    expect((onSave.mock.calls[0][0] as TileItem).size).toBe('smallplus');
  });

  it('an unchanged Small+ is saved without a size (nothing is rewritten)', async () => {
    const { onSave } = openSized('smallplus');
    await tick();
    expect(sizeSelect().getAttribute('aria-valuetext')).toBe('Small+');
    await save();
    expect(onSave.mock.calls[0][1]).toEqual({});
    expect((onSave.mock.calls[0][0] as TileItem).size).toBe('smallplus');
  });

  it('a missing size shows Medium', async () => {
    openSized(undefined);
    await tick();
    expect(sizeSelect().getAttribute('aria-valuetext')).toBe('Medium');
  });

  it('a save without picking a size passes no size (the span is untouched)', async () => {
    const { onSave } = openSized('medium');
    await tick();
    await save();
    expect(onSave).toHaveBeenCalledTimes(1);
    expect(onSave.mock.calls[0][1]).toEqual({});
    expect((onSave.mock.calls[0][0] as TileItem).size).toBe('medium');
  });

  it('picking a size stages it (checked at once) and Save passes it', async () => {
    const { onSave, checkSize } = openSized('medium');
    await tick();
    await setSize(4);
    expect(checkSize).toHaveBeenCalledWith('large');
    expect(onSave).not.toHaveBeenCalled();
    await save();
    expect(onSave.mock.calls[0][1]).toEqual({ size: 'large' });
    expect((onSave.mock.calls[0][0] as TileItem).size).toBe('large');
  });

  it('a refused size shows the reason inline and Save does not go through', async () => {
    const { onSave } = openSized('medium', vi.fn(() => 'There is no room for a large tile here.'));
    await tick();
    await setSize(4);
    expect(screen.getByRole('alert')).toHaveTextContent('There is no room for a large tile here.');
    await save();
    expect(onSave).not.toHaveBeenCalled();
    expect(screen.getByRole('alert')).toHaveTextContent('no room');
  });
});

describe('EntryEditModal URL check', () => {
  const urlInput = () => screen.getByLabelText(/^Address/) as HTMLInputElement;

  it('a mistyped URL is named in the dialog on leaving the field, and Save does not go through', async () => {
    const onSave = vi.fn();
    render(EntryEditModal, { entry: { ...entry, link: { url: 'https://ok.example', statusCheck: false } }, onSave, onCancel: vi.fn() });
    await fireEvent.input(urlInput(), { target: { value: 'http:\\\\172.16.0.1' } });
    await fireEvent.blur(urlInput());
    expect(screen.getByRole('alert').textContent).toMatch(/forward slashes/);
    expect(urlInput().getAttribute('aria-invalid')).toBe('true');
    await save();
    expect(onSave).not.toHaveBeenCalled();
  });

  it('a refused scheme is named too, and a fixed URL saves', async () => {
    const onSave = vi.fn();
    render(EntryEditModal, { entry: { ...entry, link: { url: 'https://ok.example', statusCheck: false } }, onSave, onCancel: vi.fn() });
    await fireEvent.input(urlInput(), { target: { value: 'file:///etc/passwd' } });
    await save();
    expect(onSave).not.toHaveBeenCalled();
    expect(screen.getByRole('alert').textContent).toMatch(/valid address/);
    await fireEvent.input(urlInput(), { target: { value: 'http://172.16.0.1' } });
    expect(screen.queryByRole('alert')).toBeNull();
    await save();
    expect(onSave).toHaveBeenCalledOnce();
    expect(onSave.mock.calls[0][0].link.url).toBe('http://172.16.0.1');
  });

  it('a saved address HOPS does not open (kept from v2) says why at once; Save waits, Cancel leaves it', async () => {
    const onSave = vi.fn();
    const onCancel = vi.fn();
    editMode.set(true);
    render(EntryEditModal, { entry: { ...entry, link: { url: 'rdp://pc.lan', statusCheck: false } }, onSave, onCancel });
    await tick();
    expect(screen.getByRole('alert').textContent).toBe(
      "This address uses rdp:, which HOPS doesn't open. Change it or leave the tile as it is."
    );
    await save();
    expect(onSave).not.toHaveBeenCalled();
    expect(onCancel).not.toHaveBeenCalled();
    await fireEvent.click(screen.getByRole('button', { name: /^Cancel/ }));
    expect(onCancel).toHaveBeenCalled();
    editMode.set(false);
  });
});

// Task 9.31 (A31-2): the SSH fields hold a host, a port and one user. A tile with an ssh:// address they can't hold in
// full (made as a Link tile) opens as a Link, so changing something else on it never drops or rewrites an address.
describe('EntryEditModal: a tile with an ssh:// address keeps both its addresses', () => {
  const type = () => document.querySelector<HTMLSelectElement>('#entry-type')!.value;

  /** Opens the tile, changes only its name and saves: the Tile type shown and the addresses saved. */
  async function rename(url: string, awayUrl?: string) {
    const { onSave } = open({ ...entry, link: { url, awayUrl, statusCheck: false } });
    await tick();
    const shown = type();
    await fireEvent.input(screen.getByLabelText(/^Name/), { target: { value: 'Renamed' } });
    await save();
    expect(onSave).toHaveBeenCalledOnce();
    const link = (onSave.mock.calls[0][0] as TileItem).link!;
    cleanup();
    return { shown, url: link.url, awayUrl: link.awayUrl };
  }

  it('an away address that is a web page, or that signs in as another user, is kept', async () => {
    for (const away of ['https://guac.example.com', 'ssh://admin@nas.example.net', 'ssh://nas.example.net']) {
      expect(await rename('ssh://pi@nas.lan', away)).toEqual({ shown: 'link', url: 'ssh://pi@nas.lan', awayUrl: away });
    }
  });

  it('an ssh:// address with more in it than a host, a port and a user is kept whole', async () => {
    for (const url of ['ssh://nas.lan/x', 'ssh://pi:pw@nas.lan', 'ssh://nas.lan?x=1', 'ssh://nas.lan#x']) {
      expect(await rename(url)).toEqual({ shown: 'link', url, awayUrl: undefined });
    }
    expect(await rename('ssh://nas.lan', 'ssh://nas.example.net/x')).toEqual({ shown: 'link', url: 'ssh://nas.lan', awayUrl: 'ssh://nas.example.net/x' });
  });

  it('an address whose host or user the SSH fields refuse opens as a Link, and a new name is saved', async () => {
    for (const url of ['ssh://pi@my_nas.lan', 'ssh://me%40corp.lan@nas.lan']) {
      expect(await rename(url)).toEqual({ shown: 'link', url, awayUrl: undefined });
    }
    expect(await rename('ssh://pi@nas.lan', 'ssh://pi@my_nas.lan')).toEqual({ shown: 'link', url: 'ssh://pi@nas.lan', awayUrl: 'ssh://pi@my_nas.lan' });
  });

  it('a tile the SSH fields hold in full still opens as SSH', async () => {
    expect(await rename('ssh://pi@nas.lan:2222', 'ssh://pi@nas.example.net')).toEqual({ shown: 'ssh', url: 'ssh://pi@nas.lan:2222', awayUrl: 'ssh://pi@nas.example.net' });
    expect(await rename('ssh://nas.lan')).toEqual({ shown: 'ssh', url: 'ssh://nas.lan', awayUrl: undefined });
    // Port 22 written out, or a lone / at the end, says nothing the fields don't.
    expect((await rename('ssh://pi@nas.lan:22/')).shown).toBe('ssh');
  });
});

// Task 9.31b: choosing SSH by hand on a tile whose away address the SSH fields can't hold says so before Save.
describe("EntryEditModal: choosing SSH on a tile whose away address it can't keep", () => {
  const LOST =
    "An SSH tile can't keep this tile's away address as it is. Save keeps only what Away host and Away port say, with the User above. To keep the address, choose Link under Tile type.";
  const note = () => screen.queryByTestId('ssh-away-lost')?.textContent ?? null;
  const pick = (value: string) => fireEvent.change(document.querySelector('#entry-type')!, { target: { value } });

  it('says so before Save, and choosing Link again keeps the address', async () => {
    for (const away of ['https://guac.example.com', 'ssh://admin@nas.example.net', 'ssh://pi@nas.example.net/x', 'ssh://pi@my_nas.example.net']) {
      const { onSave } = open({ ...entry, link: { url: 'ssh://pi@nas.lan', awayUrl: away, statusCheck: false } });
      await tick();
      expect(note(), away).toBeNull();
      await pick('ssh');
      expect(note(), away).toBe(LOST);
      await pick('link');
      expect(note(), away).toBeNull();
      await save();
      expect((onSave.mock.calls[0][0] as TileItem).link!.awayUrl).toBe(away);
      cleanup();
    }
  });

  // R31b-3: the note's words hold whatever the boxes hold: none, a host with another user or with a path, or one refused.
  it('saved as SSH, it keeps only what Away host and Away port say, with the User above', async () => {
    for (const [away, host, saved] of [
      ['https://guac.example.com', '', undefined],
      ['ssh://admin@nas.example.net', 'nas.example.net', 'ssh://pi@nas.example.net'],
      ['ssh://pi@nas.example.net/x', 'nas.example.net', 'ssh://pi@nas.example.net'],
      ['ssh://pi@my_nas.example.net', 'my_nas.example.net', null] // refused: nothing is saved
    ] as const) {
      const { onSave } = open({ ...entry, link: { url: 'ssh://pi@nas.lan', awayUrl: away, statusCheck: false } });
      await tick();
      await pick('ssh');
      expect((screen.getByLabelText(/^Away host/) as HTMLInputElement).value, away).toBe(host);
      expect(note(), away).toBe(LOST);
      await save();
      if (saved === null) {
        expect(onSave).not.toHaveBeenCalled();
        expect(document.querySelector('#ssh-away-host-error')?.textContent).toMatch(/^Not a valid hostname/);
      } else expect((onSave.mock.calls[0][0] as TileItem).link!.awayUrl, away).toBe(saved);
      cleanup();
    }
  });

  it('says nothing when nothing is lost: no away address, one the fields hold, or an SSH tile given another user', async () => {
    open({ ...entry, link: { url: 'https://nas.lan', statusCheck: false } });
    await pick('ssh');
    expect(note()).toBeNull();
    cleanup();
    // The address is a web page, the away address an SSH one: the user typed for the first is the away one's too.
    open({ ...entry, link: { url: 'https://nas.lan', awayUrl: 'ssh://pi@nas.example.net', statusCheck: false } });
    await pick('ssh');
    expect(note()).toBe(LOST);
    await fireEvent.input(screen.getByLabelText('User'), { target: { value: 'pi' } });
    expect(note()).toBeNull();
    cleanup();
    open({ ...entry, link: { url: 'ssh://pi@nas.lan', awayUrl: 'ssh://pi@nas.example.net', statusCheck: false } });
    await tick();
    await fireEvent.input(screen.getByLabelText('User'), { target: { value: 'root' } });
    expect(note()).toBeNull();
  });
});

// Item 19: the tile dialog matches the folder dialog's sections, order and words; tiles get Text
// colour (the same control and warning) and a Duplicate button.
describe('EntryEditModal sections, words and Text colour', () => {
  beforeEach(() => editMode.set(true));
  afterEach(() => editMode.set(false));
  const follows = (a: Element, b: Element) => !!(a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING);
  const titles = () =>
    Array.from(document.querySelectorAll('section.dialog-section')).map((sec) => sec.querySelector('h3, legend')?.textContent?.trim());

  it('Colour, Display, Status check and Move or copy are headed sections in the folder dialog order', async () => {
    render(EntryEditModal, { entry, onSave: vi.fn(), onCancel: vi.fn(), onMoveCopy: vi.fn() });
    await tick();
    expect(titles()).toEqual(['Colour', 'Display', 'Status check', 'Move or copy']);
    for (const h of ['Colour', 'Display', 'Move or copy']) expect(screen.getByRole('heading', { name: h, level: 3 })).toBeTruthy();
    const icon = screen.getByRole('button', { name: /Edit icon/ });
    expect(follows(icon, screen.getByRole('heading', { name: 'Colour' }))).toBe(true);
    // Inside Colour: the colour, Background opacity, then Text colour (the shared ones in the folder's order).
    const colour = document.querySelector('.color-label')!;
    expect(colour.textContent).toBe('Colour');
    const bg = slider(/^Background opacity/);
    const text = screen.getByText('Text colour');
    expect(follows(colour, bg)).toBe(true);
    expect(follows(bg, text)).toBe(true);
    expect(screen.getByRole('button', { name: /Move or copy to/ }).classList.contains('btn-secondary')).toBe(true);
  });

  it('uses the same words: Name, Description, Icon, Open mode', async () => {
    open();
    await tick();
    expect(screen.getByLabelText('Name *')).toBeTruthy();
    expect(screen.getByLabelText('Description')).toBeTruthy();
    expect(screen.queryByText(/Subtitle/)).toBeNull();
    expect(screen.getByText('Icon', { selector: '.label' })).toBeTruthy();
    expect(screen.getByLabelText('When clicked, open')).toBeTruthy();
  });

  it('a note keeps its fields (Body text, no open mode or status check); its icon is optional (batch T)', async () => {
    open({ ...entry, kind: 'note', icon: '' });
    await tick();
    expect(screen.getByLabelText('Body text')).toBeTruthy();
    expect(screen.getByRole('button', { name: /Choose an icon/ })).toBeTruthy();
    expect(screen.queryByLabelText('Open mode')).toBeNull();
    // Icon opacity only once the note has an icon.
    expect(screen.queryByRole('slider', { name: /^Icon opacity/ })).toBeNull();
    // Task 108: a note has a Look (its shape) before its colour; Task 120: headed "Note colour".
    expect(titles()).toEqual(['Look', 'Note colour']);
  });

  it("a note's icon is saved with it; a note without one saves none", async () => {
    const { onSave } = open({ ...entry, kind: 'note', icon: 'mdi:note' });
    await tick();
    expect(screen.getByRole('slider', { name: /^Icon opacity/ })).toBeTruthy();
    await save();
    const out = onSave.mock.calls[0][0] as TileItem;
    expect(out.kind).toBe('note');
    expect(out.icon).toBe('mdi:note');
    expect(out.link).toBeUndefined(); // a note has no link part
  });

  it('No icon: a link tile becomes text only (saved as the pointer "none"); choosing an icon again undoes it', async () => {
    const { onSave } = open({ ...entry, icon: 'mdi:server' });
    await tick();
    expect(screen.getByTestId('icon-summary-text').textContent).toContain('Built-in icon: server');
    await fireEvent.click(screen.getByRole('button', { name: /^No icon$/ }));
    await tick();
    expect(screen.getByTestId('icon-summary-text').textContent).toContain('No icon');
    expect(screen.queryByRole('button', { name: /^No icon$/ })).toBeNull();
    expect(screen.queryByRole('slider', { name: /^Icon opacity/ })).toBeNull();
    await save();
    const out = onSave.mock.calls[0][0] as TileItem;
    expect(out.icon).toBe('none');
    expect(out).not.toHaveProperty('noIcon');
    expect(out).not.toHaveProperty('iconUrl');
  });

  // With no icon drawn there is no icon look: the save sends none (Task 5.A3c; the server would drop it and say so).
  it('No icon: the icon background and icon opacity are not saved; the plain icon keeps them', async () => {
    const { onSave } = open({ ...entry, icon: 'mdi:server', iconBgColor: '#112233', iconOpacity: 0.5 });
    await tick();
    await fireEvent.click(screen.getByRole('button', { name: /^No icon$/ }));
    await tick();
    await save();
    const out = onSave.mock.calls[0][0] as TileItem;
    expect(out.icon).toBe('none');
    expect(out.iconBgColor).toBeUndefined();
    expect(out.iconOpacity).toBeUndefined();
    cleanup();
    const plain = open({ ...entry, icon: undefined, iconBgColor: '#112233', iconOpacity: 0.5 });
    await tick();
    await save();
    const kept = plain.onSave.mock.calls[0][0] as TileItem;
    expect(kept.iconBgColor).toBe('#112233');
    expect(kept.iconOpacity).toBe(0.5);
  });

  it('a note with no icon saves no icon background or icon opacity', async () => {
    const { onSave } = open({ ...entry, kind: 'note', icon: 'mdi:note', iconBgColor: '#112233', iconOpacity: 0.5 });
    await tick();
    await fireEvent.click(screen.getByRole('button', { name: /^No icon$/ }));
    await save();
    const out = onSave.mock.calls[0][0] as TileItem;
    expect(out.iconBgColor).toBeUndefined();
    expect(out.iconOpacity).toBeUndefined();
  });

  it('a link tile with no icon chosen says Default icon and saves no pointer', async () => {
    const { onSave } = open({ ...entry, icon: undefined });
    await tick();
    expect(screen.getByTestId('icon-summary-text').textContent).toContain('Default icon');
    await save();
    expect((onSave.mock.calls[0][0] as TileItem).icon ?? '').toBe('');
  });

  // Task 8.35: a note can have an icon, so its kind isn't "text only"; the words of Help.
  it('the Note kind says that it shows text, with an icon if you like', () => {
    open({ ...entry });
    const note = [...(screen.getByLabelText('Tile type') as HTMLSelectElement).options].find((o) => o.value === 'note')!;
    expect(note.textContent).toBe('Note — only shows text, with an icon if you like');
  });

  it('a note: No icon removes its icon (a note without one is text only anyway)', async () => {
    const { onSave } = open({ ...entry, kind: 'note', icon: 'mdi:note' });
    await tick();
    await fireEvent.click(screen.getByRole('button', { name: /^No icon$/ }));
    await save();
    const out = onSave.mock.calls[0][0] as TileItem;
    expect(out.icon ?? '').toBe('');
    expect(out).not.toHaveProperty('noIcon');
  });

  it('a note without an icon saves no icon (as before)', async () => {
    const { onSave } = open({ ...entry, kind: 'note', icon: '' });
    await tick();
    await save();
    const out = onSave.mock.calls[0][0] as TileItem;
    expect(out.icon ?? '').toBe('');
    expect(out).not.toHaveProperty('iconUrl');
  });

  it('Text colour: Auto by default (missing), saved as no key; Light and Dark are saved', async () => {
    const { onSave } = open({ ...entry, color: '#0f172a' });
    await tick();
    expect(screen.getByRole('radio', { name: 'Auto' })).toBeChecked();
    await save();
    expect(onSave.mock.calls[0][0].textColor).toBeUndefined();
    await fireEvent.click(screen.getByRole('radio', { name: 'Dark' }));
    await save();
    expect(onSave.mock.calls[1][0].textColor).toBe('dark');
  });

  // Batch B 2 (option A): warned only when the choice is NOT Auto's pick and below 4.5:1; Auto's pick
  // (Auto, or Light / Dark matching it) draws the colour so it reaches 4.5:1, so it never is.
  it("an explicit choice that is not Auto's pick and hard to read is warned about, as on the folder dialog; Auto's pick never is", async () => {
    open({ ...entry, color: '#64748b', textColor: 'auto' }); // slate: Auto is white; black is 4.4:1
    await tick();
    expect(screen.queryByText(/hard to read/i)).toBeNull();
    await fireEvent.click(screen.getByRole('radio', { name: 'Light' }));
    expect(screen.queryByText(/hard to read/i)).toBeNull();
    await fireEvent.click(screen.getByRole('radio', { name: 'Dark' }));
    const w = screen.getByText(/hard to read/i);
    expect(w.closest('[data-contrast-warning]')).toBeTruthy();
    expect(w.textContent).toMatch(/contrast 4\.4:1/);
  });
  it("Light on orange is Auto's pick: no warning, though white is 2.8:1 on the stored colour (it is drawn darker)", async () => {
    open({ ...entry, color: '#f97316', textColor: 'light' });
    await tick();
    expect(screen.queryByText(/hard to read/i)).toBeNull();
  });

  it('a stored Light choice shows checked', async () => {
    open({ ...entry, color: '#0f172a', textColor: 'light' });
    await tick();
    expect(screen.getByRole('radio', { name: 'Light' })).toBeChecked();
  });

  it('Duplicate sits in the footer for an existing tile (not a new one) and calls onDuplicate', async () => {
    const onDuplicate = vi.fn();
    const r = render(EntryEditModal, { entry, onSave: vi.fn(), onCancel: vi.fn(), onDelete: vi.fn(), onDuplicate });
    await tick();
    const dup = screen.getByRole('button', { name: /Duplicate/ });
    expect(dup.classList.contains('btn-secondary')).toBe(true);
    expect(follows(screen.getByRole('button', { name: /Delete/ }), dup)).toBe(true);
    expect(follows(dup, screen.getByRole('button', { name: 'Cancel' }))).toBe(true);
    await fireEvent.click(dup);
    expect(onDuplicate).toHaveBeenCalledOnce();
    r.unmount();
    render(EntryEditModal, { entry: { ...entry, id: '' }, onSave: vi.fn(), onCancel: vi.fn(), onDuplicate });
    await tick();
    expect(screen.queryByRole('button', { name: /Duplicate/ })).toBeNull();
  });
});

describe('EntryEditModal fix round 1', () => {
  beforeEach(() => editMode.set(true));
  afterEach(() => editMode.set(false));

  it('the swatches are a group named "Colour"; the label is not shown twice under the Colour heading', async () => {
    open();
    await tick();
    const g = screen.getByRole('group', { name: 'Colour' });
    expect(g.querySelector('.color-label')?.classList.contains('sr-only')).toBe(true);
  });

  it('with no colour, Text colour says it applies when the tile has a colour; a colour removes the line', async () => {
    open();
    await tick();
    expect(screen.getByText('Text colour applies when the tile has a colour.')).toBeTruthy();
    await fireEvent.click(screen.getByRole('button', { name: 'Blue' }));
    expect(screen.queryByText('Text colour applies when the tile has a colour.')).toBeNull();
  });

  it('Duplicate waits while the dialog has unsaved changes, and says why', async () => {
    const onDuplicate = vi.fn();
    render(EntryEditModal, { entry, onSave: vi.fn(), onCancel: vi.fn(), onDuplicate });
    await tick();
    const dup = screen.getByRole('button', { name: /Duplicate/ }) as HTMLButtonElement;
    expect(dup.disabled).toBe(false);
    expect(screen.queryByText('Save your changes before duplicating.')).toBeNull();
    await fireEvent.input(screen.getByLabelText('Name *'), { target: { value: 'Changed' } });
    expect(dup.disabled).toBe(true);
    expect(screen.getByText('Save your changes before duplicating.')).toBeTruthy();
    expect(dup.getAttribute('aria-describedby')).toBe('entry-dup-hint');
    // Changed back: nothing unsaved, so it can duplicate again.
    await fireEvent.input(screen.getByLabelText('Name *'), { target: { value: 'Plain' } });
    expect(dup.disabled).toBe(false);
    await fireEvent.click(screen.getByRole('radio', { name: 'Dark' }));
    expect(dup.disabled).toBe(true);
  });

  it('Move or copy to… waits while the dialog has unsaved changes, and says why, as Duplicate does (A24-2)', async () => {
    const onMoveCopy = vi.fn();
    render(EntryEditModal, { entry, onSave: vi.fn(), onCancel: vi.fn(), onMoveCopy });
    await tick();
    const move = screen.getByRole('button', { name: /Move or copy to/ }) as HTMLButtonElement;
    expect(move.disabled).toBe(false);
    expect(screen.queryByText('Save your changes before moving or copying.')).toBeNull();
    await fireEvent.input(screen.getByLabelText('Name *'), { target: { value: 'Changed' } });
    move.click(); // as a person's click: a held button ignores it
    expect(onMoveCopy).not.toHaveBeenCalled(); // it would close this dialog and lose the new name
    expect(move.disabled).toBe(true);
    expect(screen.getByText('Save your changes before moving or copying.').id).toBe(move.getAttribute('aria-describedby'));
    // Changed back: nothing unsaved, so it can move or copy again.
    await fireEvent.input(screen.getByLabelText('Name *'), { target: { value: 'Plain' } });
    expect(screen.queryByText('Save your changes before moving or copying.')).toBeNull();
    await fireEvent.click(move);
    expect(onMoveCopy).toHaveBeenCalledTimes(1);
  });

  it("a changed address or open mode is an unsaved change too (the link part, phase 3.2b step 7)", async () => {
    render(EntryEditModal, { entry, onSave: vi.fn(), onCancel: vi.fn(), onDuplicate: vi.fn() });
    await tick();
    const dup = screen.getByRole('button', { name: /Duplicate/ }) as HTMLButtonElement;
    await fireEvent.input(screen.getByLabelText('Address *'), { target: { value: 'http://other.test' } });
    expect(dup.disabled).toBe(true);
    await fireEvent.input(screen.getByLabelText('Address *'), { target: { value: 'http://x.test' } });
    expect(dup.disabled).toBe(false);
    await fireEvent.change(screen.getByLabelText('When clicked, open'), { target: { value: 'sametab' } });
    expect(dup.disabled).toBe(true);
  });
});

describe('EntryEditModal icon summary for one of your icons', () => {
  // The dashboard's icon entries, as the server sends them: one of yours is drawn from its entry (phase 3.2b step 12).
  beforeEach(() => {
    editMode.set(true);
    config.set({ dashboards: [{ id: 'd', name: 'D', path: '/d', position: 0, revision: 1, adminOnly: false, tabs: [], icons: [{ ref: 'yours:7', name: 'My NAS', address: '/pictures/7.png' }] }] } as never);
  });
  afterEach(() => { editMode.set(false); config.set(null); });

  // Rework 3.4: the browser holds no icon library; the name is the entry's, as the server sent it with the dashboard.
  it('names one of your icons from its entry: "Your icon: <name>"', async () => {
    open({ ...entry, icon: 'yours:7' });
    await tick();
    expect(screen.getByTestId('icon-summary-text').textContent?.trim()).toBe('Your icon: My NAS');
  });

  // Controller ruling, 2026-12-01: a tile already showing one of your icons keeps its `yours:<id>` pointer untouched
  // through edit and save (no address memory); a NEW pick from the picker is used as its pointer (rework 3.4, TileIconField.test).
  it('a tile whose icon HOPS can\'t draw keeps its pointer through a no-pick Edit icon and Save (review 3 #1)', async () => {
    const { onSave } = open({ ...entry, icon: 'yours:404', name: 'NAS' });
    await tick();
    expect(screen.getByTestId('icon-summary-text').textContent?.trim()).toBe('Icon missing');
    await fireEvent.click(screen.getByRole('button', { name: /Edit icon/ }));
    const dlg = await screen.findByRole('dialog', { name: 'Edit icon' });
    await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
    await save();
    expect((onSave.mock.calls[0][0] as TileItem).icon).toBe('yours:404');
  });

  it('a tile showing one of your icons keeps its pointer through the icon dialog and Save', async () => {
    const { onSave } = open({ ...entry, icon: 'yours:7', name: 'NAS' });
    await tick();
    expect((screen.getByTestId('icon-summary-image') as HTMLImageElement).getAttribute('src')).toBe('/pictures/7.png');
    await fireEvent.click(screen.getByRole('button', { name: /Edit icon/ }));
    const dlg = await screen.findByRole('dialog', { name: 'Edit icon' });
    await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
    await fireEvent.input(screen.getByLabelText('Name *'), { target: { value: 'Big NAS' } });
    await save();
    const out = onSave.mock.calls[0][0] as TileItem;
    expect(out).toMatchObject({ name: 'Big NAS', icon: 'yours:7' });
    expect(out).not.toHaveProperty('iconUrl');
  });
});

// Decision 5 (phase 3.2b step 14): Reset sets a look value absent and shows "Default"; the save holds the key absent.
describe('the tile dialog: Reset shows Default and saves the key absent', () => {
  beforeEach(() => editMode.set(true));
  afterEach(() => editMode.set(false));
  it('text opacity, icon opacity and text colour', async () => {
    const { onSave } = open({ ...entry, icon: 'mdi:server', color: '#0f172a', textOpacity: 0.5, iconOpacity: 0.4, textColor: 'light' });
    await tick();
    for (const name of ['text opacity', 'icon opacity']) {
      await fireEvent.click(screen.getByRole('button', { name: `Reset to default: ${name}` }));
      expect(screen.getByRole('button', { name: `Reset to default: ${name}` }).closest('[data-range-field]')!.textContent).toContain('Default');
    }
    await fireEvent.click(screen.getByRole('button', { name: 'Reset to default: text colour' }));
    expect(document.querySelector('[data-text-colour-value]')!.textContent).toBe('Default');
    await save();
    const out = onSave.mock.calls[0][0] as TileItem;
    expect(out.textOpacity).toBeUndefined();
    expect(out.iconOpacity).toBeUndefined();
    expect(out.textColor).toBeUndefined();
  });
});
