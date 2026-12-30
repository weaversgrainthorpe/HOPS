import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { tick } from 'svelte';

vi.mock('#lib/utils/api.ts', async () => ({
  ...(await vi.importActual<object>('#lib/utils/api.ts')),
  lookupAddress: vi.fn(),
  checkFrame: vi.fn()
}));

import * as api from '#lib/utils/api.ts';
import { toast } from '#lib/stores/toast.ts';
import EntryEditModal from './EntryEditModal.svelte';
import { editMode } from '#lib/stores/editMode.ts';
import type { TileItem } from '#lib/types/index.ts';

// R3.6-IH: choosing Inside HOPS asks HOPS whether the site lets other pages show it, and says the answer under the
// choice; it never blocks saving.
const tile = (openMode?: string): TileItem =>
  ({ id: 't1', kind: 'link', name: 'NAS', link: { url: 'https://nas.example.lan/', statusCheck: false, ...(openMode ? { openMode } : {}) }, icon: '', size: 'medium' }) as TileItem;
const frame = vi.mocked(api.checkFrame);
const line = () => screen.getByTestId('open-frame-check');
const choose = async (v: string) => {
  const sel = screen.getByLabelText('When clicked, open') as HTMLSelectElement;
  await fireEvent.change(sel, { target: { value: v } });
};

function open(e: TileItem) {
  const onSave = vi.fn();
  render(EntryEditModal, { entry: e, onSave, onCancel: vi.fn() });
  return { onSave };
}

describe('EntryEditModal Inside HOPS check', () => {
  beforeEach(() => {
    editMode.set(true);
    frame.mockReset();
    vi.mocked(api.lookupAddress).mockReset();
  });
  afterEach(() => editMode.set(false));

  it("choosing Inside HOPS for a site that refuses says so, in the warning colour, and Save still saves", async () => {
    frame.mockResolvedValue({ state: 'refuses' });
    const { onSave } = open(tile());
    await tick();
    expect(frame).not.toHaveBeenCalled();
    await choose('iframe');
    expect(frame).toHaveBeenCalledWith('https://nas.example.lan/');
    await waitFor(() => expect(line().textContent).toContain("This site doesn't let other pages show it, so Inside HOPS shows a blank window."));
    expect(line().classList.contains('warn')).toBe(true);
    const warn = vi.spyOn(toast, 'warning');
    await fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
    expect(onSave).toHaveBeenCalledTimes(1);
    expect((onSave.mock.calls[0][0] as TileItem).link?.openMode).toBe('iframe');
    // Already shown in the dialog: no second notice.
    expect(warn).not.toHaveBeenCalled();
    warn.mockRestore();
  });

  it("couldn't check says so and why; opens says so plainly", async () => {
    frame.mockResolvedValueOnce({ state: 'unknown', reason: "HOPS couldn't reach it (the name couldn't be found)" });
    open(tile());
    await tick();
    await choose('iframe');
    await waitFor(() => expect(line().textContent).toBe(
      "Couldn't check whether this site opens inside HOPS, because HOPS couldn't reach it (the name couldn't be found). If its window stays blank, choose In a new tab or In this tab."
    ));
    frame.mockResolvedValueOnce({ state: 'opens' });
    await fireEvent.input(screen.getByLabelText('Address *'), { target: { value: 'https://wiki.example.lan/' } });
    await fireEvent.blur(screen.getByLabelText('Address *'));
    await waitFor(() => expect(line().textContent).toBe('As far as HOPS can tell, this site opens inside HOPS.'));
    expect(line().classList.contains('warn')).toBe(false);
    // Another choice: the line goes, nothing more is asked.
    await choose('newtab');
    expect(line().textContent).toBe('');
    expect(frame).toHaveBeenCalledTimes(2);
  });

  it('a failed request is said, never shown as fine', async () => {
    frame.mockRejectedValue(new Error('HOPS could not be reached'));
    open(tile());
    await tick();
    await choose('iframe');
    await waitFor(() => expect(line().textContent).toContain("Couldn't check whether this site opens inside HOPS. HOPS could not be reached."));
  });

  it('saved before the answer came: an answer that needs attention comes as a notice', async () => {
    let resolve!: (v: api.FrameVerdict) => void;
    frame.mockReturnValue(new Promise((r) => { resolve = r; }));
    const warn = vi.spyOn(toast, 'warning');
    const { onSave } = open(tile());
    await tick();
    await choose('iframe');
    expect(line().textContent).toBe('Checking whether this site opens inside HOPS…');
    await fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
    expect(onSave).toHaveBeenCalledTimes(1);
    resolve({ state: 'refuses' });
    // It stays until dismissed, as HOPS's other notices that need action do (review IH-7).
    await waitFor(() => expect(warn).toHaveBeenCalledWith(expect.stringContaining('"NAS" won\'t open inside HOPS'), 0));
    expect(frame).toHaveBeenCalledTimes(1);
    warn.mockRestore();
  });

  it("opening a tile already set to Inside HOPS asks once and says the answer; Save adds no notice (review IH-8)", async () => {
    frame.mockResolvedValue({ state: 'refuses' });
    const warn = vi.spyOn(toast, 'warning');
    const { onSave } = open(tile('iframe'));
    await waitFor(() => expect(line().textContent).toContain("This site doesn't let other pages show it"));
    expect(frame).toHaveBeenCalledWith('https://nas.example.lan/');
    await fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
    expect(onSave).toHaveBeenCalledTimes(1);
    expect(frame).toHaveBeenCalledTimes(1);
    expect(warn).not.toHaveBeenCalled();
    warn.mockRestore();
  });

  it('opening a tile set another way asks nothing', async () => {
    open(tile('newtab'));
    await tick();
    expect(frame).not.toHaveBeenCalled();
    expect(line().textContent).toBe('');
  });
});
