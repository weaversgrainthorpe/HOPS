import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';
import { tick } from 'svelte';
import EntryEditModal from './EntryEditModal.svelte';
import { editMode } from '$lib/stores/editMode';
import type { Entry } from '$lib/types';

const base: Entry = {
  id: 'e1', kind: 'link', name: 'Plain', link: { url: 'http://x.test', statusCheck: true }, icon: 'mdi:lan', size: 'medium', order: 0
};
async function open(e: Entry = base) {
  const onSave = vi.fn();
  render(EntryEditModal, { entry: e, onSave, onCancel: vi.fn() });
  await tick();
  return onSave;
}
const save = () => fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
const field = (l: string) => screen.getByLabelText(l) as HTMLInputElement;
const saved = (f: ReturnType<typeof vi.fn>) => (f.mock.calls[0][0] as Entry).link;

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
    await fireEvent.input(field('Wait for an answer for'), { target: { value: '99' } });
    expect(screen.getByRole('alert').textContent).toBe('Enter a whole number of seconds from 1 to 60.');
    expect((screen.getByRole('button', { name: /^Save/ }) as HTMLButtonElement).disabled).toBe(true);
    await save();
    expect(onSave).not.toHaveBeenCalled();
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
