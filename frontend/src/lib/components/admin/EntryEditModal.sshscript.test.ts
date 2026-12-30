import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { tick } from 'svelte';

// The tile editor's Remote script type: the Computer (from Settings › HOPS helpers; offline ones marked,
// an unknown one shown as such), the Action list asked live from that computer through HOPS (said "as of"
// when it came; a text box saying why when there is none, never an old list), Show the output, When clicked,
// Stop it after, Only when signed in; no address, no status check; the server's rules checked before
// Save; switching type never leaves the other type's fields.
const h = vi.hoisted(() => ({ getHelperComputers: vi.fn(), getHelperActions: vi.fn() }));
vi.mock('#lib/utils/api.ts', async () => ({ ...(await vi.importActual<object>('#lib/utils/api.ts')), ...h }));

import EntryEditModal from './EntryEditModal.svelte';
import { editMode } from '#lib/stores/editMode.ts';
import type { Computer } from '#lib/helper/computers.ts';
import type { TileItem } from '#lib/types/index.ts';
import { formatDate } from '#lib/utils/dateTime.ts';

const link: TileItem = {
  id: 'e1', kind: 'link', name: 'Plain', link: { url: 'http://x.test', statusCheck: true }, icon: 'mdi:lan', size: 'medium'
};
const script: TileItem = {
  id: 'e2', kind: 'script', name: 'Restart Plex', script: { computer: 'h-pg', action: 'restart-plex', showOutput: true, whenClicked: 'run', signedInOnly: true }, icon: 'mdi:plex',
  size: 'medium'
};
const pc = (over: Partial<Computer>): Computer => ({
  id: 'h-pg', name: 'pgdev', account: 'sam', os: 'linux', arch: 'amd64', version: '3.2.0',
  link: 1, lastSeen: null, factsAt: null, nameShortened: false, factsShortened: { os: false, arch: false, version: false, account: false }, createdAt: '2026-11-09T10:00:00Z', pairedAt: '2026-11-09T10:00:00Z', online: true, ...over
});
const computers = [pc({}), pc({ id: 'h-nas', name: 'nas.example.lan', online: false })];
const listing = {
  folder: '/home/sam/HOPS actions',
  actions: [
    { name: 'backup', file: 'backup.sh' },
    { name: 'restart-plex', file: 'restart-plex.sh' }
  ],
  ignored: []
};

function open(e: TileItem) {
  const onSave = vi.fn();
  render(EntryEditModal, { entry: e, onSave, onCancel: vi.fn() });
  return { onSave };
}
const typeSelect = () => document.getElementById('entry-type') as HTMLSelectElement;
const save = () => fireEvent.click(screen.getByRole('button', { name: /^(Save|Create)/ }));
const text = () => (document.body.textContent ?? '').replace(/\s+/g, ' ');

const live = { listing, at: '2026-11-09T12:00:00Z' };
beforeEach(() => {
  editMode.set(true);
  h.getHelperComputers.mockReset();
  h.getHelperComputers.mockResolvedValue(computers);
  h.getHelperActions.mockReset();
  h.getHelperActions.mockResolvedValue(live);
});
const computerSelect = async () => (await screen.findByRole('combobox', { name: 'Computer *' })) as HTMLSelectElement;
async function chooseComputer(id: string) {
  await fireEvent.change(await computerSelect(), { target: { value: id } });
}
afterEach(() => editMode.set(false));

describe('EntryEditModal: remote script tiles', () => {
  it('offers the Remote script type with its own words', () => {
    open(link);
    const opt = [...typeSelect().options].find((o) => o.value === 'script');
    expect(opt?.textContent).toBe('Remote script — runs a script on a computer with the HOPS helper');
  });

  it('switching a link to Remote script: the computers (offline marked), then that computer\'s actions; saved clean', async () => {
    const { onSave } = open(link);
    await fireEvent.change(typeSelect(), { target: { value: 'script' } });
    const comp = await computerSelect();
    expect([...comp.options].map((o) => o.textContent)).toEqual(['Choose a computer…', 'pgdev', 'nas.example.lan (offline)']);
    expect(text()).toContain('Choose the computer first: its scripts are listed here.');
    expect(h.getHelperActions).not.toHaveBeenCalled();
    await chooseComputer('h-pg');
    expect(h.getHelperActions).toHaveBeenCalledWith('h-pg');
    const action = (await screen.findByRole('combobox', { name: 'Script *' })) as HTMLSelectElement;
    expect([...action.options].map((o) => o.value)).toEqual(['', 'backup', 'restart-plex']);
    expect(document.getElementById('url')).toBeNull();
    expect(document.getElementById('openMode')).toBeNull();
    expect(text()).not.toContain('Status check');
    // The responsibility line, once.
    expect(text()).toContain(
      'Whoever writes a script is responsible for its security, functionality, robustness and correctness: HOPS only runs it and shows what it prints.'
    );
    expect((screen.getByRole('checkbox', { name: 'Show what the script prints' }) as HTMLInputElement).checked).toBe(true);
    expect((screen.getByRole('radio', { name: 'Run straight away' }) as HTMLInputElement).checked).toBe(true);
    expect((screen.getByRole('checkbox', { name: "Stop it if it's still running after" }) as HTMLInputElement).checked).toBe(false);
    // Safe by default: a tile becoming a remote script tile starts on Only people signed in to HOPS.
    expect((screen.getByRole('radio', { name: 'Anyone who can see this dashboard' }) as HTMLInputElement).checked).toBe(false);
    expect((screen.getByRole('radio', { name: 'Only people signed in to HOPS' }) as HTMLInputElement).checked).toBe(true);
    expect(screen.getByRole('radio', { name: 'Anyone who can see this dashboard' }).getAttribute('aria-describedby')).toBe('script-anyone-hint');
    expect(document.getElementById('script-anyone-hint')?.textContent).toBe('Anyone who can see this dashboard can run this script, without signing in.');
    // The four groups, under their labels.
    for (const g of ['What it runs', "When it's clicked", 'While it runs', 'Who can run it']) expect(text()).toContain(g);
    // "In short" waits for a script.
    expect(screen.queryByTestId('script-in-short')).toBeNull();

    await fireEvent.change(action, { target: { value: 'backup' } });
    expect(screen.getByTestId('script-in-short').textContent).toBe(
      'In short: clicking this tile runs backup on pgdev as sam and shows what it prints. Only people signed in to HOPS can run it.'
    );
    expect(text()).toContain(`Scripts in /home/sam/HOPS actions on "pgdev", as of ${formatDate(live.at, 'dateTime')}.`);
    await save();
    expect(onSave).toHaveBeenCalledTimes(1);
    const out = onSave.mock.calls[0][0] as Record<string, unknown>;
    expect(out.kind).toBe('script');
    // The script part, every choice said (Only people signed in to HOPS, the safe default); no time limit is absent.
    expect(out.script).toEqual({ computer: 'h-pg', action: 'backup', showOutput: true, whenClicked: 'run', signedInOnly: true });
    // The link part is cleared (undefined = removed on save).
    expect('link' in out).toBe(true);
    expect(out.link).toBeUndefined();
  });

  it('a new tile takes the action as its name when it has none, and a remote script icon', async () => {
    const { onSave } = open({ ...link, id: '', name: '', icon: '', link: { statusCheck: false } });
    await fireEvent.change(typeSelect(), { target: { value: 'script' } });
    await chooseComputer('h-pg');
    const action = (await screen.findByRole('combobox', { name: 'Script *' })) as HTMLSelectElement;
    await fireEvent.change(action, { target: { value: 'restart-plex' } });
    expect((document.getElementById('name') as HTMLInputElement).value).toBe('restart-plex');
    await save();
    const out = onSave.mock.calls[0][0] as TileItem;
    expect(out.name).toBe('restart-plex');
    expect(out.icon).toBe('mdi:script-text-play-outline');
  });

  it('an existing remote script tile without the field is Only people signed in to HOPS (safe by default)', async () => {
    open(script);
    await tick();
    expect((screen.getByRole('radio', { name: 'Only people signed in to HOPS' }) as HTMLInputElement).checked).toBe(true);
  });

  it('an existing remote script tile set to Anyone keeps Anyone (stored as false)', async () => {
    const { onSave } = open({ ...script, script: { ...script.script!, signedInOnly: false } });
    await tick();
    expect((screen.getByRole('radio', { name: 'Anyone who can see this dashboard' }) as HTMLInputElement).checked).toBe(true);
    expect((screen.getByRole('radio', { name: 'Only people signed in to HOPS' }) as HTMLInputElement).checked).toBe(false);
    await waitFor(async () => expect((await computerSelect()).value).toBe('h-pg'));
    const action = (await screen.findByRole('combobox', { name: 'Script *' })) as HTMLSelectElement;
    await waitFor(() => expect(action.value).toBe('restart-plex'));
    await save();
    const out = onSave.mock.calls[0][0] as TileItem;
    expect(out.script?.signedInOnly).toBe(false);
  });

  it('a new tile made a remote script tile and switched to Anyone saves Anyone', async () => {
    const { onSave } = open({ ...link, id: '', name: '', icon: '', link: { statusCheck: false } });
    await fireEvent.change(typeSelect(), { target: { value: 'script' } });
    await chooseComputer('h-pg');
    const action = (await screen.findByRole('combobox', { name: 'Script *' })) as HTMLSelectElement;
    await fireEvent.change(action, { target: { value: 'backup' } });
    await fireEvent.click(screen.getByRole('radio', { name: 'Anyone who can see this dashboard' }));
    expect(screen.getByTestId('script-in-short').textContent).toBe(
      'In short: clicking this tile runs backup on pgdev as sam and shows what it prints. Anyone who can see this dashboard can run it.'
    );
    await save();
    const out = onSave.mock.calls[0][0] as TileItem;
    expect(out.script?.signedInOnly).toBe(false);
  });

  it('an existing tile shows its stored fields; Confirm, output off, a limit in hours and Only when signed in are saved', async () => {
    const { onSave } = open({ ...script, script: { ...script.script!, showOutput: false, whenClicked: 'confirm', stopAfterMinutes: 120, signedInOnly: false } });
    await tick();
    expect(typeSelect().value).toBe('script');
    await waitFor(async () => expect((await computerSelect()).value).toBe('h-pg'));
    const action = (await screen.findByRole('combobox', { name: 'Script *' })) as HTMLSelectElement;
    await waitFor(() => expect(action.value).toBe('restart-plex'));
    expect((screen.getByRole('checkbox', { name: 'Show what the script prints' }) as HTMLInputElement).checked).toBe(false);
    expect((screen.getByRole('radio', { name: 'Ask "Run Restart Plex?" first' }) as HTMLInputElement).checked).toBe(true);
    expect((screen.getByRole('checkbox', { name: "Stop it if it's still running after" }) as HTMLInputElement).checked).toBe(true);
    expect((screen.getByRole('textbox', { name: 'Stop it after: amount' }) as HTMLInputElement).value).toBe('2');
    expect((screen.getByRole('combobox', { name: 'Stop it after: unit' }) as HTMLSelectElement).value).toBe('hours');
    await fireEvent.input(screen.getByRole('textbox', { name: 'Stop it after: amount' }), { target: { value: '3' } });
    await fireEvent.click(screen.getByRole('radio', { name: 'Only people signed in to HOPS' }));
    expect(screen.getByTestId('script-in-short').textContent).toBe(
      'In short: clicking this tile runs restart-plex on pgdev as sam and shows a message when it starts and ends. HOPS stops it after 3 hours. Only people signed in to HOPS can run it. It asks first.'
    );
    await save();
    const out = onSave.mock.calls[0][0] as TileItem;
    expect(out).toMatchObject({
      kind: 'script', script: { computer: 'h-pg', action: 'restart-plex', showOutput: false, whenClicked: 'confirm', stopAfterMinutes: 180, signedInOnly: true }
    });
    expect(out.script?.signedInOnly).toBe(true); // Only people signed in
  });

  it('Stop it after ticked: minutes by default; a bad amount is refused with the server\'s rule', async () => {
    const { onSave } = open(script);
    await screen.findByRole('combobox', { name: 'Script *' });
    await fireEvent.click(screen.getByRole('checkbox', { name: "Stop it if it's still running after" }));
    const amount = screen.getByRole('textbox', { name: 'Stop it after: amount' }) as HTMLInputElement;
    expect((screen.getByRole('combobox', { name: 'Stop it after: unit' }) as HTMLSelectElement).value).toBe('minutes');
    await fireEvent.input(amount, { target: { value: '200' } });
    await fireEvent.change(screen.getByRole('combobox', { name: 'Stop it after: unit' }), { target: { value: 'hours' } });
    await save();
    expect(onSave).not.toHaveBeenCalled();
    expect(screen.getByRole('alert').textContent).toBe('The time limit must be a whole number from 1 to 10,080 minutes (7 days).');
    await fireEvent.input(amount, { target: { value: '5' } });
    await fireEvent.change(screen.getByRole('combobox', { name: 'Stop it after: unit' }), { target: { value: 'minutes' } });
    await save();
    expect((onSave.mock.calls[0][0] as TileItem).script?.stopAfterMinutes).toBe(5);
  });

  it('changing the unit of a saved limit keeps the unit and every other unsaved change (A24-1)', async () => {
    const { onSave } = open({ ...script, script: { ...script.script!, stopAfterMinutes: 120 } });
    await screen.findByRole('combobox', { name: 'Script *' });
    await fireEvent.input(screen.getByLabelText('Name *'), { target: { value: 'Restart the media server' } });
    const unit = screen.getByRole('combobox', { name: 'Stop it after: unit' }) as HTMLSelectElement;
    expect(unit.value).toBe('hours');
    await fireEvent.change(unit, { target: { value: 'minutes' } });
    await tick();
    expect(unit.value).toBe('minutes');
    expect((screen.getByLabelText('Name *') as HTMLInputElement).value).toBe('Restart the media server');
    await fireEvent.input(screen.getByRole('textbox', { name: 'Stop it after: amount' }), { target: { value: '45' } });
    await save();
    const out = onSave.mock.calls[0][0] as TileItem;
    expect(out.name).toBe('Restart the media server');
    expect(out.script?.stopAfterMinutes).toBe(45);
  });

  it('no action chosen: refused, saying so', async () => {
    const { onSave } = open({ ...link, id: '', name: 'X' });
    await fireEvent.change(typeSelect(), { target: { value: 'script' } });
    await chooseComputer('h-pg');
    await screen.findByRole('combobox', { name: 'Script *' });
    await save();
    expect(onSave).not.toHaveBeenCalled();
    expect(screen.getByRole('alert').textContent).toBe('Choose the script to run.');
  });

  it('no computer chosen: refused, saying so', async () => {
    const { onSave } = open({ ...link, id: '', name: 'X' });
    await fireEvent.change(typeSelect(), { target: { value: 'script' } });
    await computerSelect();
    await save();
    expect(onSave).not.toHaveBeenCalled();
    expect(screen.getAllByRole('alert').map((a) => a.textContent)).toContain('Choose the computer this script runs on.');
  });

  it('a stored computer HOPS doesn\'t know (an imported dashboard): shown as unknown, never dropped; no list of actions', async () => {
    const { onSave } = open({ ...script, script: { ...script.script!, computer: 'h-gone' } });
    const comp = await computerSelect();
    await waitFor(() => expect(comp.value).toBe('h-gone'));
    expect(comp.selectedOptions[0].textContent).toBe('Unknown computer (not set up on this HOPS)');
    expect(comp.getAttribute('aria-invalid')).toBe('true');
    expect(text()).toContain("This tile's computer isn't set up on this HOPS, so the tile can't run.");
    // Where to set it up, as plain text: no link to leave the edit by (Task 123).
    expect(screen.getByTestId('script-computer-note').textContent).toContain('set it up in Settings › HOPS helpers.');
    expect(screen.getByTestId('script-computer-note').querySelector('a')).toBeNull();
    expect(h.getHelperActions).not.toHaveBeenCalled();
    const box = (await screen.findByRole('textbox', { name: 'Script *' })) as HTMLInputElement;
    expect(box.value).toBe('restart-plex');
    expect(text()).toContain("There's no list of scripts for a computer HOPS doesn't know.");
    // Saving as it is keeps it (the admin may set the computer up later).
    await save();
    expect((onSave.mock.calls[0][0] as TileItem).script?.computer).toBe('h-gone');
  });

  it('the computers can\'t be listed: said, and the stored computer stays', async () => {
    h.getHelperComputers.mockRejectedValue(new Error("HOPS isn't answering right now."));
    open(script);
    const comp = await computerSelect();
    expect(comp.value).toBe('h-pg');
    expect(text()).toContain("HOPS couldn't list its computers: HOPS isn't answering right now.");
    expect(comp.selectedOptions[0].textContent).toBe("This tile's computer (HOPS couldn't check it)");
  });

  it('no computer has the helper yet: says so, with the way to add one', async () => {
    h.getHelperComputers.mockResolvedValue([]);
    open({ ...link, id: '' });
    await fireEvent.change(typeSelect(), { target: { value: 'script' } });
    await computerSelect();
    expect(text()).toContain('No computer has the HOPS helper yet.');
    expect(screen.getByTestId('script-computer-note').textContent).toContain('Add one in Settings › HOPS helpers.');
    expect(screen.getByTestId('script-computer-note').querySelector('a')).toBeNull();
  });

  // Phase 3.8 a5: the list is asked live; an offline computer has no list, so none is shown as if current (a6 words it).
  it('an offline computer: no last known list, only why', async () => {
    h.getHelperActions.mockResolvedValue({
      listing: null, at: null, problem: "Couldn't reach \"nas.example.lan\" — it isn't connected to HOPS. Check it is switched on and the HOPS helper is running."
    });
    open({ ...script, script: { ...script.script!, computer: 'h-nas' } });
    await screen.findByRole('textbox', { name: 'Script *' });
    expect(screen.queryByTestId('script-action-stale')).toBeNull();
    expect(text()).not.toContain('Last known');
    expect(text()).toContain("Couldn't reach \"nas.example.lan\" — it isn't connected to HOPS.");
    expect(text()).toContain("\"nas.example.lan\" is offline: the tile can't run until it's connected again.");
  });

  // Task 6.1, R5-9: a computer added again is a new one to HOPS, so the tile has to choose it again.
  it('a computer whose helper was uninstalled: choose another, or add it again and choose it here', async () => {
    h.getHelperComputers.mockResolvedValue([pc({ online: false, uninstalledAt: '2026-11-09T12:00:00Z' })]);
    open(script);
    await waitFor(() => expect(text()).toContain("so the tile can't run there. Choose another computer, or add that one again (Settings › HOPS helpers › Add a computer) and choose it here."));
  });

  it('choosing another computer lists its actions', async () => {
    open(script);
    await screen.findByRole('combobox', { name: 'Script *' });
    h.getHelperActions.mockResolvedValue({ listing: { ...listing, actions: [{ name: 'scrub', file: 'scrub.sh' }] }, at: '2026-11-09T12:00:00Z' });
    await chooseComputer('h-nas');
    await waitFor(() => expect(h.getHelperActions).toHaveBeenLastCalledWith('h-nas'));
    const action = (await screen.findByRole('combobox', { name: 'Script *' })) as HTMLSelectElement;
    await waitFor(() => expect([...action.options].map((o) => o.value)).toEqual(['', 'scrub']));
    // The tile's script isn't on the newly chosen computer: cleared, and the page says why.
    expect(action.value).toBe('');
    expect(screen.getByTestId('script-carry-note').textContent).toBe('"restart-plex" isn\'t in the HOPS actions folder on "nas.example.lan". Choose one of its scripts.');
    await fireEvent.change(action, { target: { value: 'scrub' } });
    expect(screen.queryByTestId('script-carry-note')).toBeNull();
  });

  it('choosing another computer that has the same script keeps it', async () => {
    open(script);
    await screen.findByRole('combobox', { name: 'Script *' });
    await chooseComputer('h-nas');
    await waitFor(() => expect(h.getHelperActions).toHaveBeenLastCalledWith('h-nas'));
    const action = (await screen.findByRole('combobox', { name: 'Script *' })) as HTMLSelectElement;
    await waitFor(() => expect(action.value).toBe('restart-plex'));
    expect(screen.queryByTestId('script-carry-note')).toBeNull();
  });

  it('a stored action this computer\'s folder lacks stays chosen, and says so', async () => {
    open({ ...script, script: { ...script.script!, action: 'gone' } });
    const action = (await screen.findByRole('combobox', { name: 'Script *' })) as HTMLSelectElement;
    await waitFor(() => expect(action.value).toBe('gone'));
    expect([...action.options].find((o) => o.value === 'gone')?.textContent).toBe("gone (not in that computer's HOPS actions folder)");
  });

  // Phase 3.8 a6: the four states of the live answer, each said its own way, none showing an old list.
  const neverOld = () => {
    for (const old of ['Last known', 'last list', 'HOPS has no list', "hasn't seen its actions", '(from ']) expect(text()).not.toContain(old);
    expect(screen.queryByTestId('script-action-stale')).toBeNull();
  };
  it("can't reach the computer: a text box keeping the tile's script, with the server's words as the reason", async () => {
    const problem = "Couldn't reach \"pgdev\" — it didn't answer within 10 seconds. Check it is switched on and the HOPS helper is running.";
    h.getHelperActions.mockResolvedValue({ listing: null, at: null, problem });
    const { onSave } = open(script);
    const box = (await screen.findByRole('textbox', { name: 'Script *' })) as HTMLInputElement;
    expect(box.value).toBe('restart-plex');
    expect(screen.getByTestId('script-action-note').textContent?.replace(/\s+/g, ' ').trim()).toBe(problem);
    expect(text()).not.toContain('as of');
    neverOld();
    await fireEvent.input(box, { target: { value: 'a/b' } });
    await save();
    expect(onSave).not.toHaveBeenCalled();
    expect(screen.getByRole('alert').textContent).toContain("A script name can't contain a slash or backslash");
    await fireEvent.input(box, { target: { value: 'restart-plex' } });
    await save();
    expect((onSave.mock.calls[0][0] as TileItem).script?.action).toBe('restart-plex');
  });

  it("the scripts can't be asked for: a text box, saying so with HOPS's reason", async () => {
    h.getHelperActions.mockRejectedValue(new Error("HOPS isn't answering right now."));
    open(script);
    const box = (await screen.findByRole('textbox', { name: 'Script *' })) as HTMLInputElement;
    expect(box.value).toBe('restart-plex');
    expect(text()).toContain('Couldn\'t get the scripts on "pgdev": HOPS isn\'t answering right now.');
    neverOld();
  });

  it("the HOPS actions folder can't be read: its words, and a text box (never an empty list read as fine)", async () => {
    const folderError =
      "The HOPS actions folder /x doesn't exist. Create it on that computer, or install the helper again with another folder (Settings › HOPS helpers › Add a computer › Options).";
    h.getHelperActions.mockResolvedValue({ listing: { folder: '/x', actions: [], ignored: [], folderError }, at: '2026-11-09T12:00:00Z' });
    open(script);
    const box = (await screen.findByRole('textbox', { name: 'Script *' })) as HTMLInputElement;
    expect(box.value).toBe('restart-plex');
    expect(screen.getByTestId('script-action-note').textContent?.replace(/\s+/g, ' ').trim()).toBe(folderError);
    expect(text()).not.toContain('No scripts in');
    neverOld();
  });

  it('reached, and the HOPS actions folder is empty: says so "as of", with a text box', async () => {
    const at = '2026-11-09T12:00:00Z';
    h.getHelperActions.mockResolvedValue({ listing: { folder: '/x', actions: [], ignored: [] }, at });
    open(script);
    const box = (await screen.findByRole('textbox', { name: 'Script *' })) as HTMLInputElement;
    expect(box.value).toBe('restart-plex');
    expect(text()).toContain(`No scripts in /x on "pgdev" yet, as of ${formatDate(at, 'dateTime')}.`);
    neverOld();
  });

  it('a live list says when it was read, and no old words', async () => {
    open(script);
    await screen.findByRole('combobox', { name: 'Script *' });
    expect(screen.getByTestId('script-action-note').textContent?.replace(/\s+/g, ' ').trim()).toBe(
      `Scripts in /home/sam/HOPS actions on "pgdev", as of ${formatDate(live.at, 'dateTime')}.`
    );
    neverOld();
  });

  it('a later choice of computer wins over an earlier answer that comes after it', async () => {
    let answerFirst!: (v: unknown) => void;
    h.getHelperActions.mockImplementation((id: string) =>
      id === 'h-pg'
        ? new Promise((r) => (answerFirst = r))
        : Promise.resolve({ listing: { ...listing, actions: [{ name: 'scrub', file: 'scrub.sh' }] }, at: '2026-11-09T12:05:00Z' })
    );
    open(script);
    await waitFor(() => expect(h.getHelperActions).toHaveBeenCalledWith('h-pg'));
    expect(text()).toContain('Asking "pgdev" for its scripts…');
    await chooseComputer('h-nas');
    const action = (await screen.findByRole('combobox', { name: 'Script *' })) as HTMLSelectElement;
    await waitFor(() => expect([...action.options].map((o) => o.value)).toContain('scrub'));
    answerFirst(live);
    await tick();
    await tick();
    expect([...(screen.getByRole('combobox', { name: 'Script *' }) as HTMLSelectElement).options].map((o) => o.value)).not.toContain('backup');
    expect(text()).toContain(`Scripts in /home/sam/HOPS actions on "nas.example.lan", as of ${formatDate('2026-11-09T12:05:00Z', 'dateTime')}.`);
  });

  it('switching a remote script tile to a link drops its script part', async () => {
    const { onSave } = open({ ...script, script: { ...script.script!, showOutput: false, whenClicked: 'confirm', stopAfterMinutes: 5, signedInOnly: true } });
    await screen.findByRole('combobox', { name: 'Script *' });
    await fireEvent.change(typeSelect(), { target: { value: 'link' } });
    await fireEvent.input(document.getElementById('url')!, { target: { value: 'http://y.test' } });
    await save();
    const out = onSave.mock.calls[0][0] as Record<string, unknown>;
    expect(out.kind).toBe('link');
    expect('script' in out).toBe(true);
    expect(out.script).toBeUndefined();
  });

  it('a link tile never asks for computers or actions', async () => {
    open(link);
    await tick();
    expect(h.getHelperComputers).not.toHaveBeenCalled();
    expect(h.getHelperActions).not.toHaveBeenCalled();
  });
});
