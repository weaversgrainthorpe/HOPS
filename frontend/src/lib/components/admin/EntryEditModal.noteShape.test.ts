// Task 108: a note's dialog has a Look picker, as the folder dialog's: Plain and the six note shapes, each a
// radio named by its label with a live preview. Plain is saved as no shape; a link tile never has one. A wide
// note's dialog says what its Size does.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';
import { tick } from 'svelte';
import EntryEditModal from './EntryEditModal.svelte';
import { editMode } from '$lib/stores/editMode';
import type { Entry } from '$lib/types';

const note: Entry = { id: 'n1', type: 'note', name: 'Note', url: '', icon: '', openMode: 'newtab', size: 'medium', order: 0 };
const link: Entry = { id: 'l1', name: 'Link', url: 'http://x.test', icon: 'mdi:lan', openMode: 'newtab', size: 'medium', order: 0 };

function open(e: Entry) {
  const onSave = vi.fn();
  render(EntryEditModal, { entry: e, onSave, onCancel: vi.fn() });
  return onSave;
}
const save = () => fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
const LABELS = ['Plain', 'Speech bubble', 'Thought bubble', 'Sticky note', 'Pinned note', 'Taped note', 'Index card'];

beforeEach(() => editMode.set(true));
afterEach(() => editMode.set(false));

describe('the note Look picker', () => {
  it('lists Plain and the six shapes, each with a preview; Plain is picked for a note with none', async () => {
    open(note);
    await tick();
    const group = screen.getByRole('radiogroup', { name: 'Look' });
    const radios = [...group.querySelectorAll('input[type="radio"]')] as HTMLInputElement[];
    expect(radios.map((r) => r.closest('label')!.textContent!.trim())).toEqual(LABELS);
    expect((screen.getByRole('radio', { name: 'Plain' }) as HTMLInputElement).checked).toBe(true);
    for (const shape of ['plain', 'speech', 'thought', 'sticky', 'pinned', 'taped', 'index-card']) {
      expect(group.querySelector(`[data-note-preview="${shape}"]`), shape).not.toBeNull();
    }
    // The previews are decoration.
    expect(group.querySelector('[data-note-preview="sticky"]')!.getAttribute('aria-hidden')).toBe('true');
  });
  it('picking a shape saves it; the stored one is shown when the dialog opens', async () => {
    const onSave = open(note);
    await tick();
    await fireEvent.click(screen.getByRole('radio', { name: 'Speech bubble' }));
    await save();
    expect(onSave).toHaveBeenCalledTimes(1);
    expect(onSave.mock.calls[0][0].shape).toBe('speech');
  });
  it('a stored shape is picked when the dialog opens; Plain saves no shape', async () => {
    const onSave = open({ ...note, shape: 'taped' });
    await tick();
    expect((screen.getByRole('radio', { name: 'Taped note' }) as HTMLInputElement).checked).toBe(true);
    await fireEvent.click(screen.getByRole('radio', { name: 'Plain' }));
    await save();
    const saved = onSave.mock.calls[0][0];
    expect('shape' in saved ? saved.shape : undefined).toBeUndefined();
  });
  it('a link tile has no Look picker and saves no shape', async () => {
    const onSave = open({ ...link, shape: 'sticky' } as Entry);
    await tick();
    expect(screen.queryByRole('radiogroup', { name: 'Look' })).toBeNull();
    await save();
    expect(onSave.mock.calls[0][0].shape).toBeUndefined();
  });
  it('a wide note says its height follows its text and what picking a Size does; a square one does not', async () => {
    open({ ...note, kind: 'tile', placement: { x: 0, y: 0, w: 30, h: 3 } } as unknown as Entry);
    await tick();
    expect(screen.getByTestId('wide-note-hint').textContent).toMatch(/height follows its text.*Size's square again.*drag its right edge/);
  });
  it('a square note has no wide hint', async () => {
    open({ ...note, kind: 'tile', placement: { x: 0, y: 0, w: 4, h: 4 } } as unknown as Entry);
    await tick();
    expect(screen.queryByTestId('wide-note-hint')).toBeNull();
  });
});
