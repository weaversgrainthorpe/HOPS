// Task 108: a note's dialog has a Look picker, as the folder dialog's: Rounded (Task 134; stored `plain`) and the
// six note shapes, each a radio named by its label with a live preview. Rounded is saved as no shape; a link tile never has one. A wide
// note's dialog says what its Size does.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';
import { tick } from 'svelte';
import EntryEditModal from './EntryEditModal.svelte';
import { editMode } from '#lib/stores/editMode.ts';
import type { TileItem } from '#lib/types/index.ts';

const note: TileItem = { id: 'n1', kind: 'note', name: 'Note', icon: '', size: 'medium' };
const link: TileItem = { id: 'l1', kind: 'link', name: 'Link', link: { url: 'http://x.test', statusCheck: false }, icon: 'mdi:lan', size: 'medium' };

function open(e: TileItem) {
  const onSave = vi.fn();
  render(EntryEditModal, { entry: e, onSave, onCancel: vi.fn() });
  return onSave;
}
const save = () => fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
const LABELS = ['Rounded', 'Speech bubble', 'Thought bubble', 'Sticky note', 'Pinned note', 'Taped note', 'Index card'];

beforeEach(() => editMode.set(true));
afterEach(() => editMode.set(false));

describe('the note Look picker', () => {
  it('lists Rounded and the six shapes, each with a preview; Rounded is picked for a note with none', async () => {
    open(note);
    await tick();
    const group = screen.getByRole('radiogroup', { name: 'Look' });
    const radios = [...group.querySelectorAll('input[type="radio"]')] as HTMLInputElement[];
    expect(radios.map((r) => r.closest('label')!.textContent!.trim())).toEqual(LABELS);
    expect((screen.getByRole('radio', { name: 'Rounded' }) as HTMLInputElement).checked).toBe(true);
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
    expect(onSave.mock.calls[0][0].note?.shape).toBe('speech');
  });
  it('a stored shape is picked when the dialog opens; Rounded saves no shape', async () => {
    const onSave = open({ ...note, note: { shape: 'taped', noteDroop: false } });
    await tick();
    expect((screen.getByRole('radio', { name: 'Taped note' }) as HTMLInputElement).checked).toBe(true);
    await fireEvent.click(screen.getByRole('radio', { name: 'Rounded' }));
    await save();
    const saved = onSave.mock.calls[0][0];
    expect(saved.note).toBeDefined();
    expect(saved.note.shape).toBeUndefined();
  });
  it('a link tile has no Look picker and saves no shape', async () => {
    const onSave = open({ ...link, note: { shape: 'sticky', noteDroop: false } } as TileItem);
    await tick();
    expect(screen.queryByRole('radiogroup', { name: 'Look' })).toBeNull();
    await save();
    expect(onSave.mock.calls[0][0].note?.shape).toBeUndefined();
  });
  it('a wide note says its height follows its text and what picking a Size does; a square one does not', async () => {
    open({ ...note, placement: { x: 0, y: 0, w: 30, h: 3 } } as unknown as TileItem);
    await tick();
    expect(screen.getByTestId('wide-note-hint').textContent).toMatch(/height follows its text.*Size's square again.*drag its right edge/);
  });
  it('a square note has no wide hint', async () => {
    open({ ...note, placement: { x: 0, y: 0, w: 4, h: 4 } } as unknown as TileItem);
    await tick();
    expect(screen.getByRole('radiogroup', { name: 'Look' })).toBeTruthy(); // it is a note's dialog
    await tick();
    expect(screen.queryByTestId('wide-note-hint')).toBeNull();
  });
});

// Task 120 (owner: "Pin colour and Colour: it is not clear what this is"): a note's own colour has its own
// heading, "Note colour", after Look (the folder dialog's order of Look and Colour, tenet 12), so it can't be
// read as part of the pin settings. Pin colour stays under Pin, inside Look. Other tiles keep "Colour".
describe("the note dialog's colour", () => {
  const sectionTitles = () =>
    Array.from(document.querySelectorAll('section.dialog-section')).map((sec) => sec.querySelector('h3, legend')?.textContent?.trim());
  const follows = (a: Element, b: Element) => !!(a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING);

  it('a Pinned note: Look, then Pin, then Pin colour, all inside Look; then the Note colour section', async () => {
    open({ ...note, note: { shape: 'pinned', noteDroop: false } });
    await tick();
    expect(sectionTitles()).toEqual(['Look', 'Note colour']);
    const look = screen.getByRole('heading', { name: 'Look', level: 3 });
    const lookSection = look.closest('section')!;
    const pin = screen.getByRole('radiogroup', { name: 'Pin' });
    const pinColour = screen.getByRole('group', { name: 'Pin colour' });
    const noteColour = screen.getByRole('heading', { name: 'Note colour', level: 3 });
    expect(lookSection.contains(pin) && lookSection.contains(pinColour)).toBe(true);
    expect(follows(look, pin) && follows(pin, pinColour) && follows(pinColour, noteColour)).toBe(true);
    expect(lookSection.contains(noteColour)).toBe(false);
    // Its own section, named by its heading; the swatch group inside keeps its own name ("Colour"), so the
    // heading's words are said once, not twice.
    const block = noteColour.closest('section')!;
    expect(block.hasAttribute('data-colour-block')).toBe(true);
    expect(document.getElementById(block.getAttribute('aria-labelledby')!)).toBe(noteColour);
    const swatches = block.querySelector('.color-picker')!;
    expect(document.getElementById(swatches.getAttribute('aria-labelledby')!)!.textContent).toBe('Colour');
    expect(screen.queryAllByText('Note colour')).toHaveLength(1);
  });

  it('a link tile keeps its "Colour" section where it was', async () => {
    open(link);
    await tick();
    expect(screen.getByRole('heading', { name: 'Colour', level: 3 }).closest('[data-colour-block]')).not.toBeNull();
    expect(screen.queryByRole('heading', { name: 'Note colour' })).toBeNull();
    expect(screen.queryByRole('heading', { name: 'Look' })).toBeNull();
  });
});
