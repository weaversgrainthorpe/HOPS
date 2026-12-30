// The folder dialog's 3.2 settings: what a closed folder shows (a folder icon, or its items' icons
// 2 × 2 or 3 × 3) and how its items are sized when it is open (each at its own size, or all the same
// size on the contents-size slider, which waits while "own" is chosen).
import { describe, it, expect, vi } from 'vitest';
import { render, screen, fireEvent, within } from '@testing-library/svelte';
import FolderEditModal from './FolderEditModal.svelte';
import type { FolderItem } from '#lib/types/layout.ts';

const f = (extra: Omit<Partial<FolderItem>, 'folder'> & { folder?: Partial<FolderItem['folder']> } = {}): FolderItem => ({
  kind: 'folder', id: 'f1', name: 'Media', size: 'medium',
  placement: { x: 0, y: 0, w: 12, h: 8 }, ...extra, folder: { open: true, contentSize: 'medium', items: [], showTitle: true, stopsStatusChecks: false, ...extra.folder }
});
const save = () => fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
const saved = (onSave: ReturnType<typeof vi.fn>) => onSave.mock.calls[0][0];

describe('Starts: the folder part\'s open, a yes/no', () => {
  it('a minimised folder opens with Minimised picked; Open saves open true, and Minimised saves false', async () => {
    for (const [start, choice, want] of [[false, 'Open', true], [true, 'Minimised', false], [false, 'Minimised', false]] as const) {
      const onSave = vi.fn();
      const { unmount } = render(FolderEditModal, { folder: f({ folder: { open: start } }), onSave, onCancel: vi.fn() });
      expect(screen.getByRole('radio', { name: start ? 'Open' : 'Minimised' })).toBeChecked();
      await fireEvent.click(screen.getByRole('radio', { name: choice }));
      await save();
      expect(saved(onSave).folder.open, `${start} → ${choice}`).toBe(want);
      unmount();
    }
  });
});

describe('When minimised, show', () => {
  it('offers a folder icon and its items\' icons 2 × 2 (checked when absent) or 3 × 3', () => {
    render(FolderEditModal, { folder: f(), onSave: vi.fn(), onCancel: vi.fn() });
    const g = screen.getByRole('radiogroup', { name: 'When minimised, show' });
    expect(within(g).getAllByRole('radio').map((r) => r.closest('label')!.textContent!.trim())).toEqual([
      'A folder icon', "Icons of what's inside, 2 × 2", "Icons of what's inside, 3 × 3"
    ]);
    expect(within(g).getByRole('radio', { name: "Icons of what's inside, 2 × 2" })).toBeChecked();
  });
  it('3 × 3 saves minimisedIcon contents9; a folder icon saves own; 2 × 2 removes the field', async () => {
    for (const [choice, want] of [["Icons of what's inside, 3 × 3", 'contents9'], ['A folder icon', 'own'], ["Icons of what's inside, 2 × 2", undefined]] as const) {
      const onSave = vi.fn();
      const { unmount } = render(FolderEditModal, { folder: f({ folder: { minimisedIcon: 'contents9' }, icon: 'yours:1' }), onSave, onCancel: vi.fn() });
      await fireEvent.click(screen.getByRole('radio', { name: choice }));
      await save();
      expect(saved(onSave).folder.minimisedIcon, choice).toBe(want);
      unmount();
    }
  });
  it('a stored 3 × 3 opens checked', () => {
    render(FolderEditModal, { folder: f({ folder: { minimisedIcon: 'contents9' } }), onSave: vi.fn(), onCancel: vi.fn() });
    expect(screen.getByRole('radio', { name: "Icons of what's inside, 3 × 3" })).toBeChecked();
  });
});

describe('When open, its tiles are', () => {
  it('a 3.1 folder (no itemSizing) is all the same size; an own folder each at its own size', () => {
    const { unmount } = render(FolderEditModal, { folder: f(), onSave: vi.fn(), onCancel: vi.fn() });
    const g = screen.getByRole('radiogroup', { name: 'When open, its tiles are' });
    expect(within(g).getByRole('radio', { name: 'All the same size' })).toBeChecked();
    expect(within(g).getByRole('radio', { name: 'Each at its own size' })).not.toBeChecked();
    unmount();
    render(FolderEditModal, { folder: f({ folder: { itemSizing: 'own' } }), onSave: vi.fn(), onCancel: vi.fn() });
    expect(screen.getByRole('radio', { name: 'Each at its own size' })).toBeChecked();
  });
  it('the one-size slider is disabled while own is chosen', async () => {
    render(FolderEditModal, { folder: f({ folder: { itemSizing: 'own' } }), onSave: vi.fn(), onCancel: vi.fn() });
    const slider = screen.getByRole('slider', { name: 'Contents size' }) as HTMLInputElement;
    expect(slider.disabled).toBe(true);
    await fireEvent.click(screen.getByRole('radio', { name: 'All the same size' }));
    expect(slider.disabled).toBe(false);
    await fireEvent.click(screen.getByRole('radio', { name: 'Each at its own size' }));
    expect(slider.disabled).toBe(true);
  });
  it('own saves itemSizing own; all the same size removes the field (missing = one size)', async () => {
    let onSave = vi.fn();
    const r = render(FolderEditModal, { folder: f(), onSave, onCancel: vi.fn() });
    await fireEvent.click(screen.getByRole('radio', { name: 'Each at its own size' }));
    await save();
    expect(saved(onSave).folder.itemSizing).toBe('own');
    r.unmount();
    onSave = vi.fn();
    render(FolderEditModal, { folder: f({ folder: { itemSizing: 'own' } }), onSave, onCancel: vi.fn() });
    await fireEvent.click(screen.getByRole('radio', { name: 'All the same size' }));
    await save();
    expect('itemSizing' in saved(onSave).folder).toBe(true);
    expect(saved(onSave).folder.itemSizing).toBeUndefined();
  });
  it('the closed size is "Size when closed"', () => {
    render(FolderEditModal, { folder: f(), onSave: vi.fn(), onCancel: vi.fn() });
    expect(screen.getByRole('slider', { name: 'Size when minimised' })).toBeTruthy();
  });
});

// Decision 5 (phase 3.2b step 14): Reset sets a look value absent and shows "Default"; the save holds the key absent.
describe('the folder dialog: Reset shows Default and saves the key absent', () => {
  it('background opacity and text colour', async () => {
    const onSave = vi.fn();
    render(FolderEditModal, { folder: f({ color: '#334455', opacity: 0.5, textColor: 'dark' }), onSave, onCancel: vi.fn() });
    expect(screen.getByLabelText(/^Background opacity/).closest('[data-range-field]')!.textContent).toContain('50%');
    await fireEvent.click(screen.getByRole('button', { name: 'Reset to default: background opacity' }));
    expect(screen.getByLabelText(/^Background opacity/).closest('[data-range-field]')!.textContent).toContain('Default');
    await fireEvent.click(screen.getByRole('button', { name: 'Reset to default: text colour' }));
    expect(document.querySelector('[data-text-colour-value]')!.textContent).toBe('Default');
    await save();
    expect(saved(onSave).opacity).toBeUndefined();
    expect(saved(onSave).textColor).toBeUndefined();
  });
});

// Decision 5 (review 3 #5): every look value at its default is written absent: Rounded, Medium contents, Left tab.
describe('the folder dialog writes defaults absent', () => {
  it('a Rounded folder of Medium contents saves no shape and no contents size', async () => {
    const onSave = vi.fn();
    render(FolderEditModal, { folder: f({ folder: { shape: 'rounded', contentSize: 'medium' } }), onSave, onCancel: vi.fn() });
    await save();
    const part = saved(onSave).folder;
    expect(part.shape).toBeUndefined();
    expect(part.contentSize).toBeUndefined();
    expect(part.tabPosition).toBeUndefined();
  });
  it('a tab shape at Left saves no tab position; Large contents and the shape are written', async () => {
    const onSave = vi.fn();
    render(FolderEditModal, { folder: f({ folder: { shape: 'folder-paper', tabPosition: 'left', contentSize: 'large' } }), onSave, onCancel: vi.fn() });
    await save();
    const part = saved(onSave).folder;
    expect(part.shape).toBe('folder-paper');
    expect(part.tabPosition).toBeUndefined();
    expect(part.contentSize).toBe('large');
  });
});
