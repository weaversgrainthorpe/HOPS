import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { tick } from 'svelte';

// The tile editor's SSH script type: the Action list from the HOPS helper (or a text box saying where
// the list comes from), Show the output, When clicked, Stop it after; no address, no status check;
// the server's rules checked before Save; switching type never leaves the other type's fields.
const h = vi.hoisted(() => ({ listActions: vi.fn() }));
vi.mock('$lib/helper/client', async () => ({ ...(await vi.importActual<object>('$lib/helper/client')), ...h }));

import EntryEditModal from './EntryEditModal.svelte';
import { editMode } from '$lib/stores/editMode';
import { HelperError } from '$lib/helper/client';
import type { Entry } from '$lib/types';

const link: Entry = {
  id: 'e1', type: 'link', name: 'Plain', url: 'http://x.test', icon: 'mdi:lan', openMode: 'newtab', size: 'medium', order: 0,
  statusCheck: { type: 'http', enabled: true, interval: 60 }
};
const script: Entry = {
  id: 'e2', type: 'sshScript', name: 'Restart Plex', action: 'restart-plex', url: '', icon: 'mdi:plex', openMode: 'newtab',
  size: 'medium', order: 0
};
const listing = {
  folder: '/home/sam/HOPS actions',
  actions: [
    { name: 'backup', file: 'backup.sh' },
    { name: 'restart-plex', file: 'restart-plex.sh' }
  ],
  ignored: []
};

function open(e: Entry) {
  const onSave = vi.fn();
  render(EntryEditModal, { entry: e, onSave, onCancel: vi.fn() });
  return { onSave };
}
const typeSelect = () => document.getElementById('entry-type') as HTMLSelectElement;
const save = () => fireEvent.click(screen.getByRole('button', { name: /^(Save|Create)/ }));
const text = () => (document.body.textContent ?? '').replace(/\s+/g, ' ');

beforeEach(() => {
  editMode.set(true);
  h.listActions.mockReset();
  h.listActions.mockResolvedValue(listing);
});
afterEach(() => editMode.set(false));

describe('EntryEditModal: SSH script tiles', () => {
  it('offers the SSH script type with its own words', () => {
    open(link);
    const opt = [...typeSelect().options].find((o) => o.value === 'script');
    expect(opt?.textContent).toBe("SSH script — runs a script from this computer's HOPS actions folder");
  });

  it('switching a link to SSH script: the list from the helper, the fields, no address or status check; saved clean', async () => {
    const { onSave } = open(link);
    await fireEvent.change(typeSelect(), { target: { value: 'script' } });
    const action = (await screen.findByRole('combobox', { name: 'Action *' })) as HTMLSelectElement;
    expect([...action.options].map((o) => o.value)).toEqual(['', 'backup', 'restart-plex']);
    expect(document.getElementById('url')).toBeNull();
    expect(document.getElementById('openMode')).toBeNull();
    expect(text()).not.toContain('Status check');
    // The responsibility line, once.
    expect(text()).toContain(
      'Whoever writes a script is responsible for its security, functionality, robustness and correctness: HOPS only runs it and shows what it prints.'
    );
    expect((screen.getByRole('checkbox', { name: 'Show the output' }) as HTMLInputElement).checked).toBe(true);
    expect((screen.getByRole('combobox', { name: 'When clicked' }) as HTMLSelectElement).value).toBe('run');
    expect((screen.getByRole('checkbox', { name: 'Stop it after' }) as HTMLInputElement).checked).toBe(false);

    await fireEvent.change(action, { target: { value: 'backup' } });
    await save();
    expect(onSave).toHaveBeenCalledTimes(1);
    const out = onSave.mock.calls[0][0] as Record<string, unknown>;
    expect(out.type).toBe('sshScript');
    expect(out.action).toBe('backup');
    // The link fields are cleared (undefined = removed on save), the defaults stored as absent.
    for (const k of ['url', 'awayUrl', 'openMode', 'statusCheck', 'showOutput', 'whenClicked', 'stopAfterMinutes']) {
      expect(k in out ? out[k] : undefined).toBeUndefined();
    }
    expect('url' in out).toBe(true);
  });

  it('a new tile takes the action as its name when it has none, and an SSH script icon', async () => {
    const { onSave } = open({ ...link, id: '', name: '', icon: '', url: '' });
    await fireEvent.change(typeSelect(), { target: { value: 'script' } });
    const action = (await screen.findByRole('combobox', { name: 'Action *' })) as HTMLSelectElement;
    await fireEvent.change(action, { target: { value: 'restart-plex' } });
    expect((document.getElementById('name') as HTMLInputElement).value).toBe('restart-plex');
    await save();
    const out = onSave.mock.calls[0][0] as Entry;
    expect(out.name).toBe('restart-plex');
    expect(out.icon).toBe('mdi:script-text-play-outline');
  });

  it('an existing tile shows its stored fields; Confirm, output off and a limit in hours are saved', async () => {
    const { onSave } = open({ ...script, showOutput: false, whenClicked: 'confirm', stopAfterMinutes: 120 });
    await tick();
    expect(typeSelect().value).toBe('script');
    const action = (await screen.findByRole('combobox', { name: 'Action *' })) as HTMLSelectElement;
    await waitFor(() => expect(action.value).toBe('restart-plex'));
    expect((screen.getByRole('checkbox', { name: 'Show the output' }) as HTMLInputElement).checked).toBe(false);
    expect((screen.getByRole('combobox', { name: 'When clicked' }) as HTMLSelectElement).value).toBe('confirm');
    expect((screen.getByRole('checkbox', { name: 'Stop it after' }) as HTMLInputElement).checked).toBe(true);
    expect((screen.getByRole('textbox', { name: 'Stop it after: amount' }) as HTMLInputElement).value).toBe('2');
    expect((screen.getByRole('combobox', { name: 'Stop it after: unit' }) as HTMLSelectElement).value).toBe('hours');
    await fireEvent.input(screen.getByRole('textbox', { name: 'Stop it after: amount' }), { target: { value: '3' } });
    await save();
    const out = onSave.mock.calls[0][0] as Entry;
    expect(out).toMatchObject({ type: 'sshScript', action: 'restart-plex', showOutput: false, whenClicked: 'confirm', stopAfterMinutes: 180 });
  });

  it('Stop it after ticked: minutes by default; a bad amount is refused with the server\'s rule', async () => {
    const { onSave } = open(script);
    await screen.findByRole('combobox', { name: 'Action *' });
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Stop it after' }));
    const amount = screen.getByRole('textbox', { name: 'Stop it after: amount' }) as HTMLInputElement;
    expect((screen.getByRole('combobox', { name: 'Stop it after: unit' }) as HTMLSelectElement).value).toBe('minutes');
    await fireEvent.input(amount, { target: { value: '200' } });
    await fireEvent.change(screen.getByRole('combobox', { name: 'Stop it after: unit' }), { target: { value: 'hours' } });
    await save();
    expect(onSave).not.toHaveBeenCalled();
    expect(screen.getByRole('alert').textContent).toBe('Stop it after must be a whole number from 1 to 10080 minutes (168 hours).');
    await fireEvent.input(amount, { target: { value: '5' } });
    await fireEvent.change(screen.getByRole('combobox', { name: 'Stop it after: unit' }), { target: { value: 'minutes' } });
    await save();
    expect((onSave.mock.calls[0][0] as Entry).stopAfterMinutes).toBe(5);
  });

  it('no action chosen: refused, saying so', async () => {
    const { onSave } = open({ ...link, id: '', name: 'X' });
    await fireEvent.change(typeSelect(), { target: { value: 'script' } });
    await screen.findByRole('combobox', { name: 'Action *' });
    await save();
    expect(onSave).not.toHaveBeenCalled();
    expect(screen.getByRole('alert').textContent).toBe('Choose the script to run: a script name of 1 to 200 characters.');
  });

  it('a stored action this computer\'s folder lacks stays chosen, and says so', async () => {
    open({ ...script, action: 'gone' });
    const action = (await screen.findByRole('combobox', { name: 'Action *' })) as HTMLSelectElement;
    await waitFor(() => expect(action.value).toBe('gone'));
    expect([...action.options].find((o) => o.value === 'gone')?.textContent).toBe("gone (not in this computer's HOPS actions folder)");
  });

  it.each([
    [new HelperError('not-connected'), "This browser isn't connected to the HOPS helper on this computer."],
    [new HelperError('not-found', 'refused'), "HOPS can't find the HOPS helper on this computer."]
  ])('no list (%s): a text box with the note where the list comes from, and why', async (err, why) => {
    h.listActions.mockRejectedValue(err);
    const { onSave } = open(script);
    const box = (await screen.findByRole('textbox', { name: 'Action *' })) as HTMLInputElement;
    expect(box.value).toBe('restart-plex');
    expect(text()).toContain('The list comes from the HOPS helper on this computer.');
    expect(text()).toContain(why);
    expect(screen.getByRole('link', { name: "This computer's helper" }).getAttribute('href')).toBe('/helper');
    await fireEvent.input(box, { target: { value: 'a/b' } });
    await save();
    expect(onSave).not.toHaveBeenCalled();
    expect(screen.getByRole('alert').textContent).toContain("A script name can't contain / or \\");
  });

  it('no list while the browser may be asking: the browser-prompt hint too', async () => {
    const e = new HelperError('not-found', 'nothing answered');
    e.promptPossible = true;
    h.listActions.mockRejectedValue(e);
    open(script);
    await screen.findByRole('textbox', { name: 'Action *' });
    expect(text()).toContain('Your browser may be asking whether HOPS can reach programs on this computer. Choose Allow.');
  });

  it('the HOPS actions folder can\'t be read: its error, and a text box (never an empty list read as fine)', async () => {
    h.listActions.mockResolvedValue({ folder: '/x', actions: [], ignored: [], folderError: 'open /x: no such file or directory' });
    open(script);
    await screen.findByRole('textbox', { name: 'Action *' });
    expect(text()).toContain("The HOPS actions folder can't be read, so HOPS can't list its actions.");
    expect(text()).toContain('open /x: no such file or directory');
  });

  it('an empty HOPS actions folder says so, with a text box', async () => {
    h.listActions.mockResolvedValue({ folder: '/x', actions: [], ignored: [] });
    open(script);
    await screen.findByRole('textbox', { name: 'Action *' });
    expect(text()).toContain('No scripts in the HOPS actions folder on this computer yet.');
  });

  it('switching an SSH script tile to a link drops the four SSH script fields', async () => {
    const { onSave } = open({ ...script, showOutput: false, whenClicked: 'confirm', stopAfterMinutes: 5 });
    await screen.findByRole('combobox', { name: 'Action *' });
    await fireEvent.change(typeSelect(), { target: { value: 'link' } });
    await fireEvent.input(document.getElementById('url')!, { target: { value: 'http://y.test' } });
    await save();
    const out = onSave.mock.calls[0][0] as Record<string, unknown>;
    expect(out.type).toBe('link');
    for (const k of ['action', 'showOutput', 'whenClicked', 'stopAfterMinutes']) {
      expect(k in out).toBe(true);
      expect(out[k]).toBeUndefined();
    }
  });

  it('a link tile never asks the helper for its list', async () => {
    open(link);
    await tick();
    expect(h.listActions).not.toHaveBeenCalled();
  });
});
