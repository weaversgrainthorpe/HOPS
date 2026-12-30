import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen } from '@testing-library/svelte';
import { tick } from 'svelte';
import EntryEditModal from './EntryEditModal.svelte';
import { editMode } from '#lib/stores/editMode.ts';
import type { TileItem } from '#lib/types/index.ts';

// Batch T part 1: the tile dialog's field order (Jonathan, 2026-11-07). The focus order is the
// document order, so checking the document order checks both.
const link: TileItem = { id: 'e1', kind: 'link', name: 'Plain', link: { url: 'http://x.test', statusCheck: false }, icon: 'mdi:lan', size: 'medium' };

const follows = (a: Element, b: Element) => !!(a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING);
function inOrder(els: Element[]) {
  for (let i = 0; i + 1 < els.length; i++) expect(follows(els[i], els[i + 1]), `item ${i} before item ${i + 1}`).toBe(true);
}
const titles = () =>
  Array.from(document.querySelectorAll('section.dialog-section')).map((sec) => sec.querySelector('h3, legend')?.textContent?.trim());

describe('EntryEditModal field order', () => {
  beforeEach(() => editMode.set(true));
  afterEach(() => editMode.set(false));

  it('a link tile: Tile type, Address, Away address, Name, Description, Icon, Size, then Colour; Open mode stays in Display', async () => {
    render(EntryEditModal, { entry: link, onSave: vi.fn(), onCancel: vi.fn(), onMoveCopy: vi.fn() });
    await tick();
    inOrder([
      screen.getByLabelText('Tile type'),
      screen.getByLabelText('Address *'),
      screen.getByLabelText('Away address (optional)'),
      screen.getByLabelText('Name *'),
      screen.getByLabelText('Description'),
      screen.getByRole('button', { name: /Edit icon/ }),
      screen.getByRole('slider', { name: /^Size/ }),
      screen.getByRole('heading', { name: 'Colour' }),
      screen.getByRole('heading', { name: 'Display' }),
      screen.getByLabelText('When clicked, open')
    ]);
    // Size is no longer in the Display section.
    const display = screen.getByRole('heading', { name: 'Display' }).closest('section')!;
    expect(display.querySelector('[role="slider"], input[type="range"]')).toBeNull();
    expect(titles()).toEqual(['Colour', 'Display', 'Status check', 'Move or copy']);
  });

  it('a note tile: Tile type, Name, Body text, Icon, Size, Look, then Colour (no Display section left)', async () => {
    render(EntryEditModal, { entry: { ...link, kind: 'note', icon: '' }, onSave: vi.fn(), onCancel: vi.fn() });
    await tick();
    inOrder([
      screen.getByLabelText('Tile type'),
      screen.getByLabelText('Name *'),
      screen.getByLabelText('Body text'),
      screen.getByRole('button', { name: /Choose an icon/ }),
      screen.getByRole('slider', { name: /^Size/ }),
      // Task 108: the note's look sits before its colour, as on the folder dialog; Task 120: "Note colour".
      screen.getByRole('heading', { name: 'Look' }),
      screen.getByRole('heading', { name: 'Note colour' })
    ]);
    expect(titles()).toEqual(['Look', 'Note colour']);
  });

  it('an SSH tile is unchanged: Name, Description, Host …, Icon, then Colour, then Size and Open mode under Display', async () => {
    render(EntryEditModal, { entry: { ...link, link: { url: 'ssh://pi@nas.lan', statusCheck: false } }, onSave: vi.fn(), onCancel: vi.fn() });
    await tick();
    inOrder([
      screen.getByLabelText('Tile type'),
      screen.getByLabelText('Name *'),
      screen.getByLabelText('Description'),
      screen.getByLabelText('Host *'),
      screen.getByRole('button', { name: /Edit icon/ }),
      screen.getByRole('heading', { name: 'Colour' }),
      screen.getByRole('heading', { name: 'Display' }),
      screen.getByRole('slider', { name: /^Size/ }),
      screen.getByLabelText('When clicked, open')
    ]);
  });
});
