// Task 139: a note's Look has a choice for where a Speech bubble's tail (Tail) or a Thought bubble's bubbles (Bubbles)
// sit, where a Pinned note's pin goes (Pin position) and whether it droops (Droop, only at Left or Right), and which
// corner of a Sticky note is folded (Fold). Each shows only for its shape, is kept when the shape changes, and the
// defaults are saved as no key.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, fireEvent, cleanup } from '@testing-library/svelte';
import { tick } from 'svelte';
import EntryEditModal from './EntryEditModal.svelte';
import { editMode } from '#lib/stores/editMode.ts';
import type { TileItem } from '#lib/types/index.ts';

const note: TileItem = { id: 'n1', kind: 'note', name: 'Note', icon: '', size: 'medium' };

function open(e: TileItem) {
  const onSave = vi.fn();
  render(EntryEditModal, { entry: e, onSave, onCancel: vi.fn() });
  return onSave;
}
const save = () => fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
const group = (name: string) => screen.queryByRole('radiogroup', { name });
const labelsOf = (name: string) =>
  [...group(name)!.querySelectorAll('input[type="radio"]')].map((r) => r.closest('label')!.textContent!.trim());
const pick = (groupName: string, label: string) =>
  fireEvent.click([...group(groupName)!.querySelectorAll('label')].find((l) => l.textContent!.trim() === label)!.querySelector('input')!);
const checked = (groupName: string) =>
  ([...group(groupName)!.querySelectorAll('input')] as HTMLInputElement[]).find((r) => r.checked)!.closest('label')!.textContent!.trim();

beforeEach(() => editMode.set(true));
afterEach(() => editMode.set(false));

describe('Task 139: where the tail, bubbles, pin and fold go', () => {
  it('each choice shows only for its shape', async () => {
    const cases: [string, string[]][] = [
      ['Speech bubble', ['Tail']], ['Thought bubble', ['Bubbles']], ['Pinned note', ['Pin position']], ['Sticky note', ['Fold']],
      ['Rounded', []], ['Taped note', []], ['Index card', []]
    ];
    open(note);
    await tick();
    for (const [shape, shown] of cases) {
      await fireEvent.click(screen.getByRole('radio', { name: shape }));
      for (const name of ['Tail', 'Bubbles', 'Pin position', 'Droop', 'Fold']) {
        expect(group(name) !== null, `${shape}: ${name}`).toBe(shown.includes(name));
      }
    }
  });
  it('the choices in the order they sit on the note, the default picked for a note with none', async () => {
    open({ ...note, note: { shape: 'speech', noteDroop: false } });
    await tick();
    expect(labelsOf('Tail')).toEqual(['Left', 'Centre', 'Right']);
    expect(checked('Tail')).toBe('Left');
    await fireEvent.click(screen.getByRole('radio', { name: 'Thought bubble' }));
    expect(labelsOf('Bubbles')).toEqual(['Left', 'Centre', 'Right']);
    await fireEvent.click(screen.getByRole('radio', { name: 'Pinned note' }));
    expect(labelsOf('Pin position')).toEqual(['Left', 'Centre', 'Right']);
    expect(checked('Pin position')).toBe('Centre');
    await fireEvent.click(screen.getByRole('radio', { name: 'Sticky note' }));
    expect(labelsOf('Fold')).toEqual(['Right', 'Left']);
    expect(checked('Fold')).toBe('Right');
  });
  it('Pin position and Droop come right under the Pin, above Pin colour (owner 2026-11-23)', async () => {
    open({ ...note, note: { shape: 'pinned', notePinAt: 'left', noteDroop: false } });
    await tick();
    const order = [...document.querySelectorAll('[data-pin-choice], [data-pin-at-choice], [data-droop-choice], [data-pin-colour-choice], [data-pin-metal]')]
      .map((el) => [...el.attributes].map((a) => a.name).find((n) => n.startsWith('data-p') || n.startsWith('data-d')));
    expect(order).toEqual(['data-pin-choice', 'data-pin-at-choice', 'data-droop-choice', 'data-pin-colour-choice']);
  });
  it('Droop shows only when the pin is at the Left or Right', async () => {
    open({ ...note, note: { shape: 'pinned', noteDroop: false } });
    await tick();
    expect(group('Droop')).toBeNull();
    await pick('Pin position', 'Left');
    expect(labelsOf('Droop')).toEqual(['Straight', 'Droops']);
    expect(checked('Droop')).toBe('Straight');
    await pick('Pin position', 'Right');
    expect(group('Droop')).not.toBeNull();
    await pick('Pin position', 'Centre');
    expect(group('Droop')).toBeNull();
  });
  it('each choice is saved; the defaults save no key', async () => {
    const onSave = open({ ...note, note: { shape: 'pinned', noteDroop: false } });
    await tick();
    await pick('Pin position', 'Right');
    await pick('Droop', 'Droops');
    await fireEvent.click(screen.getByRole('radio', { name: 'Speech bubble' }));
    await pick('Tail', 'Centre');
    await fireEvent.click(screen.getByRole('radio', { name: 'Sticky note' }));
    await pick('Fold', 'Left');
    await save();
    const saved = onSave.mock.calls[0][0] as TileItem;
    // Kept whatever the shape (the note is now a Sticky note).
    expect(saved).toMatchObject({ note: { shape: 'sticky', noteTail: 'centre', notePinAt: 'right', noteDroop: true, noteFold: 'left' } });

    cleanup();
    const onSave2 = open({ ...note, note: { shape: 'pinned', noteDroop: false } });
    await tick();
    await save();
    const plain = onSave2.mock.calls[0][0] as TileItem;
    for (const k of ['noteTail', 'notePinAt', 'noteFold'] as const) expect(plain.note?.[k], k).toBeUndefined();
    expect(plain.note?.noteDroop).toBe(false);
  });
  it('a stored choice is picked when the dialog opens, and kept when the shape changes and back', async () => {
    const onSave = open({ ...note, note: { shape: 'pinned', notePinAt: 'left', noteDroop: true, noteTail: 'right', noteFold: 'left' } });
    await tick();
    expect(checked('Pin position')).toBe('Left');
    expect(checked('Droop')).toBe('Droops');
    await fireEvent.click(screen.getByRole('radio', { name: 'Thought bubble' }));
    expect(checked('Bubbles')).toBe('Right');
    await fireEvent.click(screen.getByRole('radio', { name: 'Pinned note' }));
    expect(checked('Pin position')).toBe('Left');
    await save();
    expect(onSave.mock.calls[0][0]).toMatchObject({ note: { notePinAt: 'left', noteDroop: true, noteTail: 'right', noteFold: 'left' } });
  });
  it('the Droops preview is turned; the Straight one is not', async () => {
    open({ ...note, note: { shape: 'pinned', notePinAt: 'left', noteDroop: false } });
    await tick();
    const cards = [...group('Droop')!.querySelectorAll('.look-shape')] as HTMLElement[];
    expect(cards[0].style.transform).toBe('');
    expect(cards[1].style.transform).toMatch(/rotate\(3deg\)/);
  });
});
