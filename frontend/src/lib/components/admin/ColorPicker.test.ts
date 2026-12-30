import { describe, it, expect } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import ColorPicker from './ColorPicker.svelte';

// The box under the swatches takes a colour code typed one key at a time, as a person types it: it never rewrites
// what is being typed, and only a whole code chooses a colour.
const NOT_A_CODE = "That isn't a colour code, so the colour hasn't changed. Type # and then 6 characters, each 0 to 9 or a to f, or pick a colour above.";

/** The picker, with its choice handed back to it as every dialog does. */
function open(selectedColor?: string) {
  const picked: (string | undefined)[] = [];
  const view = render(ColorPicker, {
    props: {
      selectedColor,
      onSelect: (c: string | undefined) => {
        picked.push(c);
        void view.rerender({ selectedColor: c });
      }
    }
  });
  return { picked };
}
const box = () => screen.getByRole('textbox', { name: 'Custom colour (hex)' }) as HTMLInputElement;
/** Types `text` at the end of what the box holds, a key at a time; the box takes 7 characters, as its maxlength says. */
async function type(text: string) {
  for (const ch of text) {
    if (box().value.length >= box().maxLength) continue;
    await fireEvent.input(box(), { target: { value: box().value + ch } });
  }
}

describe('ColorPicker: a colour code typed into the box', () => {
  it('a whole code typed one key at a time chooses that colour, and nothing on the way', async () => {
    const { picked } = open();
    await type('#1e293b');
    expect(box().value).toBe('#1e293b');
    expect(picked).toEqual(['#1e293b']);
  });

  it('a code that starts as another colour does (yellow: #fff, then #ffff00) chooses only the whole one', async () => {
    const { picked } = open('#ef4444');
    await type('#ffff00');
    expect(box().value).toBe('#ffff00');
    expect(picked).toEqual(['#ffff00']);
  });

  it('a colour of your own can be edited in the box: a character taken off, another typed', async () => {
    const { picked } = open('#1e293b');
    expect(box().value).toBe('#1e293b');
    await fireEvent.input(box(), { target: { value: '#1e293' } });
    expect(box().value).toBe('#1e293');
    expect(picked).toEqual([]);
    await type('c');
    expect(picked).toEqual(['#1e293c']);
  });

  it('a 3-character code is taken when the box is left, or on Enter', async () => {
    const { picked } = open();
    await type('#1e2');
    expect(picked).toEqual([]);
    await fireEvent.blur(box());
    expect(picked).toEqual(['#11ee22']);
    expect(box().value).toBe('#11ee22');
    await fireEvent.input(box(), { target: { value: '#abc' } });
    await fireEvent.keyDown(box(), { key: 'Enter' });
    expect(picked).toEqual(['#11ee22', '#aabbcc']);
  });

  it('something that is no colour code is refused in words when the box is left, and the words go once it is typed in', async () => {
    const { picked } = open('#1e293b');
    await fireEvent.input(box(), { target: { value: '#1e29' } });
    expect(screen.queryByRole('alert')).toBeNull();
    await fireEvent.blur(box());
    expect(screen.getByRole('alert').textContent).toBe(NOT_A_CODE);
    expect(box().getAttribute('aria-invalid')).toBe('true');
    expect(box().getAttribute('aria-describedby')).toBe(screen.getByRole('alert').id);
    expect(picked).toEqual([]);
    await type('3');
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('Enter on something that is no colour code never saves the dialog as if it had been taken', async () => {
    open();
    await type('blue');
    // fireEvent answers false when the key's own action (sending the form) was stopped.
    expect(await fireEvent.keyDown(box(), { key: 'Enter' })).toBe(false);
    expect(screen.getByRole('alert').textContent).toBe(NOT_A_CODE);
  });

  it('picking a swatch, or leaving the box empty, puts the box and its words right', async () => {
    const { picked } = open('#1e293b');
    await fireEvent.input(box(), { target: { value: '#zz' } });
    await fireEvent.blur(box());
    await fireEvent.click(screen.getByRole('button', { name: 'Red' }));
    expect(picked).toEqual(['#ef4444']);
    expect(screen.queryByRole('alert')).toBeNull();
    expect(box().value).toBe('');
    await fireEvent.blur(box());
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('an old colour that is no code stays as it is when the box is only passed through', async () => {
    const { picked } = open('rebeccapurple');
    expect(box().value).toBe('rebeccapurple');
    await fireEvent.blur(box());
    expect(picked).toEqual([]);
    expect(screen.queryByRole('alert')).toBeNull();
    expect(box().value).toBe('rebeccapurple');
  });
});

// The colour input itself is see-through over its swatch, so the swatch shows that it has the keyboard's focus.
describe('ColorPicker: the Custom colour input shows its focus', () => {
  it('its swatch is outlined while the input has the focus', () => {
    const css = readFileSync(resolve(process.cwd(), 'src/lib/components/admin/ColorPicker.svelte'), 'utf8').split('<style')[1] ?? '';
    expect(css).toMatch(/\.custom-picker-input:focus-visible \+ \.custom-picker-swatch\s*\{[^}]*outline:\s*2px solid var\(--accent-solid\)/);
  });
});
