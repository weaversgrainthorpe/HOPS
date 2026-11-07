import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { tick } from 'svelte';

vi.mock('$lib/utils/api', async () => ({
  ...(await vi.importActual<object>('$lib/utils/api')),
  lookupAddress: vi.fn()
}));

import * as api from '$lib/utils/api';
import EntryEditModal from './EntryEditModal.svelte';
import { editMode } from '$lib/stores/editMode';
import type { Entry } from '$lib/types';

// Batch T part 2: leaving the Address fills in Name and Icon (never over the admin's), and says so.
const blank: Entry = { id: '', name: '', url: '', icon: '', openMode: 'newtab', size: 'medium', order: 0 } as Entry;
const lookup = vi.mocked(api.lookupAddress);

function open(e: Entry = blank) {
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
    lookup.mockResolvedValue({ host: 'pi.lan', reached: true, name: 'Pi-hole', nameSource: 'app', app: 'Pi-hole', iconUrl: '/api/icons/dashboard/pi-hole.svg' });
    const { onSave } = open();
    await tick();
    await typeAddress('http://pi.lan/admin/');
    expect(lookup).toHaveBeenCalledWith('http://pi.lan/admin/');
    await waitFor(() => expect(status()).toBe('Name and icon filled in from pi.lan'));
    expect(name().value).toBe('Pi-hole');
    expect(screen.getByText('Custom uploaded icon')).toBeTruthy();
    // Leaving it again unchanged does not look it up again.
    await fireEvent.blur(address());
    expect(lookup).toHaveBeenCalledTimes(1);
    await fireEvent.click(screen.getByRole('button', { name: /^Create/ }));
    const out = onSave.mock.calls[0][0] as Entry;
    expect(out.name).toBe('Pi-hole');
    expect(out.iconUrl).toBe('/api/icons/dashboard/pi-hole.svg');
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
    open({ ...blank, id: 'e1', name: 'Router', url: 'http://old.lan/', icon: 'mdi:router' });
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
    await waitFor(() => expect(status()).toBe("Reached nas.lan but didn't recognise it — name filled in from the address"));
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
    await typeAddress('nas.lan');
    expect(lookup).not.toHaveBeenCalled();
    expect(status()).toBe('');
  });
});
