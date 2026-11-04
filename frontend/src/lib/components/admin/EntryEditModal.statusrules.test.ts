import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';
import { tick } from 'svelte';
import EntryEditModal from './EntryEditModal.svelte';
import { editMode } from '$lib/stores/editMode';
import type { Entry } from '$lib/types';

const base: Entry = {
  id: 'e1', name: 'Plain', url: 'http://x.test', icon: 'mdi:lan', openMode: 'newtab', size: 'medium', order: 0,
  statusCheck: { type: 'http', enabled: true, interval: 60 }
};
async function open(e: Entry = base) {
  const onSave = vi.fn();
  render(EntryEditModal, { entry: e, onSave, onCancel: vi.fn() });
  await tick();
  return onSave;
}
const save = () => fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
const field = (l: string) => screen.getByLabelText(l) as HTMLInputElement;
const saved = (f: ReturnType<typeof vi.fn>) => (f.mock.calls[0][0] as Entry).statusCheck;

describe('EntryEditModal status rules', () => {
  beforeEach(() => editMode.set(true));
  afterEach(() => editMode.set(false));

  it('an unchanged tile saves its statusCheck exactly', async () => {
    const onSave = await open();
    await save();
    expect(saved(onSave)).toEqual({ type: 'http', enabled: true, interval: 60 });
  });

  it('writes the three rules, trimmed', async () => {
    const onSave = await open();
    await fireEvent.input(field('Timeout for this tile (seconds)'), { target: { value: ' 20 ' } });
    await fireEvent.click(screen.getByRole('radio', { name: 'Only these answers' }));
    await fireEvent.input(screen.getByPlaceholderText('e.g. 200-299, 404'), { target: { value: ' 200-299, 404 ' } });
    await fireEvent.input(field('Page must contain'), { target: { value: ' Welcome ' } });
    await save();
    expect(saved(onSave)).toEqual({
      type: 'http', enabled: true, interval: 60, upCodes: '200-299, 404', mustContain: 'Welcome', timeoutSeconds: 20
    });
  });

  it('clearing a field removes the key', async () => {
    const onSave = await open({
      ...base, statusCheck: { type: 'http', enabled: true, interval: 60, timeoutSeconds: 5, upCodes: '404', mustContain: 'x' }
    });
    await fireEvent.input(field('Timeout for this tile (seconds)'), { target: { value: '' } });
    await fireEvent.click(screen.getByRole('radio', { name: /^Normal/ }));
    await fireEvent.input(field('Page must contain'), { target: { value: '' } });
    await save();
    expect(saved(onSave)).toEqual({ type: 'http', enabled: true, interval: 60 });
    expect(saved(onSave)).not.toHaveProperty('mustContain');
  });

  it('is hidden while the check is Off', async () => {
    await open({ ...base, statusCheck: { type: 'http', enabled: false, interval: 60 } });
    expect(screen.queryByLabelText('Page must contain')).toBeNull();
    await fireEvent.click(screen.getByRole('radio', { name: 'On' }));
    expect(screen.getByLabelText('Page must contain')).toBeTruthy();
  });

  it('Save is disabled with the reason shown while a rule is invalid', async () => {
    const onSave = await open();
    await fireEvent.input(field('Timeout for this tile (seconds)'), { target: { value: '99' } });
    expect(screen.getByRole('alert').textContent).toBe('Enter a whole number of seconds from 1 to 60');
    expect((screen.getByRole('button', { name: /^Save/ }) as HTMLButtonElement).disabled).toBe(true);
    await save();
    expect(onSave).not.toHaveBeenCalled();
  });

  it('an ssh:// URL hides the two web-only controls and leaves their stored values alone', async () => {
    const onSave = await open({
      ...base, url: 'ssh://host', statusCheck: { type: 'http', enabled: true, interval: 60, upCodes: '404', mustContain: 'x' }
    });
    expect(screen.getByLabelText('Timeout for this tile (seconds)')).toBeTruthy();
    expect(screen.queryByLabelText('Page must contain')).toBeNull();
    await fireEvent.input(field('Timeout for this tile (seconds)'), { target: { value: '7' } });
    await save();
    expect(saved(onSave)).toEqual({ type: 'http', enabled: true, interval: 60, upCodes: '404', mustContain: 'x', timeoutSeconds: 7 });
  });
});
