import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';
import { tick } from 'svelte';
// The Remote script type asks for the computers with the HOPS helper: none here.
vi.mock('#lib/utils/api.ts', async () => ({ ...(await vi.importActual<object>('#lib/utils/api.ts')), getHelperComputers: vi.fn().mockResolvedValue([]) }));
import EntryEditModal from './EntryEditModal.svelte';
import { editMode } from '#lib/stores/editMode.ts';
import type { TileItem } from '#lib/types/index.ts';

const base: TileItem = {
  id: 'e1', kind: 'link', name: 'Plain', link: { url: 'http://x.test', statusCheck: true }, icon: 'mdi:lan', size: 'medium'
};
async function open(e: TileItem = base) {
  const onSave = vi.fn();
  render(EntryEditModal, { entry: e, onSave, onCancel: vi.fn() });
  await tick();
  return onSave;
}
const save = () => fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
const field = (l: string) => screen.getByLabelText(l) as HTMLInputElement;
const saved = (f: ReturnType<typeof vi.fn>) => (f.mock.calls[0][0] as TileItem).link;

describe('EntryEditModal status rules', () => {
  beforeEach(() => editMode.set(true));
  afterEach(() => editMode.set(false));

  it('an unchanged tile saves its link part exactly', async () => {
    const onSave = await open();
    await save();
    expect(saved(onSave)).toEqual({ url: 'http://x.test', statusCheck: true });
  });

  it('writes the three rules, trimmed', async () => {
    const onSave = await open();
    await fireEvent.input(field('Wait for an answer for'), { target: { value: ' 20 ' } });
    await fireEvent.click(screen.getByRole('radio', { name: 'Only these answer codes' }));
    await fireEvent.input(screen.getByPlaceholderText('e.g. 200-299, 404'), { target: { value: ' 200-299, 404 ' } });
    await fireEvent.input(field('Page must contain'), { target: { value: ' Welcome ' } });
    await save();
    // The codes box's text is read into ranges at Save (the field's input: phase 3.2b step 7).
    expect(saved(onSave)).toEqual({
      url: 'http://x.test', statusCheck: true, upCodes: [{ from: 200, to: 299 }, { from: 404, to: 404 }], mustContain: 'Welcome', timeoutSeconds: 20
    });
  });

  it('clearing a field removes the key', async () => {
    const onSave = await open({
      ...base, link: { url: 'http://x.test', statusCheck: true, timeoutSeconds: 5, upCodes: [{ from: 404, to: 404 }], mustContain: 'x' }
    });
    await fireEvent.input(field('Wait for an answer for'), { target: { value: '' } });
    await fireEvent.click(screen.getByRole('radio', { name: /^Normal/ }));
    await fireEvent.input(field('Page must contain'), { target: { value: '' } });
    await save();
    expect(saved(onSave)).toEqual({ url: 'http://x.test', statusCheck: true });
    expect(saved(onSave)).not.toHaveProperty('mustContain');
  });

  it('is hidden while the check is Off', async () => {
    await open({ ...base, link: { url: 'http://x.test', statusCheck: false } });
    expect(screen.queryByLabelText('Page must contain')).toBeNull();
    await fireEvent.click(screen.getByRole('radio', { name: 'On' }));
    expect(screen.getByLabelText('Page must contain')).toBeTruthy();
  });

  it('Save is disabled with the reason shown while a rule is invalid', async () => {
    const onSave = await open();
    await fireEvent.input(field('Wait for an answer for'), { target: { value: '121' } });
    expect(screen.getByRole('alert').textContent).toBe('Enter a whole number of seconds from 1 to 120.');
    expect((screen.getByRole('button', { name: /^Save/ }) as HTMLButtonElement).disabled).toBe(true);
    await save();
    expect(onSave).not.toHaveBeenCalled();
  });

  it.each(['note', 'script'])('a wrong rule holds Save only while its box is there: the type changed to %s, Save is on again (A24-5)', async (kind) => {
    const onSave = await open();
    await fireEvent.input(field('Wait for an answer for'), { target: { value: '121' } });
    const button = screen.getByRole('button', { name: /^Save/ }) as HTMLButtonElement;
    expect(button.disabled).toBe(true);
    const type = document.getElementById('entry-type') as HTMLSelectElement;
    await fireEvent.change(type, { target: { value: kind } });
    expect(screen.queryByLabelText('Wait for an answer for')).toBeNull();
    expect(button.disabled).toBe(false);
    if (kind === 'note') {
      await save();
      expect(onSave.mock.calls[0][0]).toMatchObject({ kind: 'note', name: 'Plain' });
      expect(saved(onSave)).toBeUndefined();
    }
    // Back to a link: the wrong wait shows again, and holds Save again.
    await fireEvent.change(type, { target: { value: 'link' } });
    expect(screen.getByRole('alert').textContent).toBe('Enter a whole number of seconds from 1 to 120.');
    expect(button.disabled).toBe(true);
  });

  it('codes the box cannot read are never dropped: the box says why, and Save is off until they are right', async () => {
    const onSave = await open({ ...base, link: { url: 'http://x.test', statusCheck: true, upCodes: [{ from: 404, to: 404 }] } });
    await fireEvent.input(screen.getByPlaceholderText('e.g. 200-299, 404'), { target: { value: '200-, x' } });
    // The box says why at once, and Save is off.
    expect(screen.getByRole('alert').textContent).toBe('"200-" isn\'t a code or range: use numbers like 404 or 200-299');
    expect((screen.getByRole('button', { name: /^Save/ }) as HTMLButtonElement).disabled).toBe(true);
    // Save is the form's one button that saves, so Enter in a field does nothing either while it is off.
    const form = document.getElementById('entry-edit-form') as HTMLFormElement;
    expect([...form.elements].filter((e) => (e as HTMLButtonElement).type === 'submit')).toEqual([screen.getByRole('button', { name: /^Save/ })]);
    // Fixed: Save writes the ranges.
    await fireEvent.input(screen.getByPlaceholderText('e.g. 200-299, 404'), { target: { value: '200-299' } });
    await save();
    expect(saved(onSave)).toEqual({ url: 'http://x.test', statusCheck: true, upCodes: [{ from: 200, to: 299 }] });
  });

  it('an emptied list under "Only these answer codes" is never saved as Normal: Save is off until it is one or the other (A35-3)', async () => {
    const onSave = await open({ ...base, link: { url: 'http://x.test', statusCheck: true, upCodes: [{ from: 404, to: 404 }] } });
    await fireEvent.input(screen.getByPlaceholderText('e.g. 200-299, 404'), { target: { value: '' } });
    expect(screen.getByRole('button', { name: /^Save/ })).toBeDisabled();
    await save();
    expect(onSave).not.toHaveBeenCalled();
    await fireEvent.click(screen.getByRole('radio', { name: /^Normal/ }));
    await save();
    expect(saved(onSave)).toEqual({ url: 'http://x.test', statusCheck: true });
  });

  it('an ssh:// URL hides the two web-only controls and leaves their stored values alone', async () => {
    const onSave = await open({
      ...base, link: { url: 'ssh://host', statusCheck: true, upCodes: [{ from: 404, to: 404 }], mustContain: 'x' }
    });
    expect(screen.getByLabelText('Wait for an answer for')).toBeTruthy();
    expect(screen.queryByLabelText('Page must contain')).toBeNull();
    await fireEvent.input(field('Wait for an answer for'), { target: { value: '7' } });
    await save();
    expect(saved(onSave)).toEqual({ url: 'ssh://host', statusCheck: true, upCodes: [{ from: 404, to: 404 }], mustContain: 'x', timeoutSeconds: 7 });
  });
});
