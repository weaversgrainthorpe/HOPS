import { describe, it, expect, afterEach } from 'vitest';
import { render, screen } from '@testing-library/svelte';
import { tick } from 'svelte';
import ConfirmModal from './ConfirmModal.svelte';
import { confirm, confirmChoice, closeConfirmModal } from '#lib/stores/confirmModal.ts';

afterEach(() => closeConfirmModal(false));

describe('ConfirmModal buttons', () => {
  it('a button that names a shared action shows that action icon', async () => {
    render(ConfirmModal);
    void confirm({ title: 'Delete it?', message: 'Gone for good.', confirmText: 'Delete', confirmStyle: 'danger' });
    await tick();
    expect(screen.getByRole('button', { name: 'Cancel' })).toHaveAttribute('data-icon', 'mdi:close');
    expect(screen.getByRole('button', { name: 'Delete' })).toHaveAttribute('data-icon', 'mdi:trash-can');
  });

  it('Save / Discard / Keep editing: Save and Discard get theirs, Keep editing none', async () => {
    render(ConfirmModal);
    void confirmChoice({ title: 'Unsaved', message: 'Save first?', confirmText: 'Save', alternateText: 'Discard', cancelText: 'Keep editing' });
    await tick();
    expect(screen.getByRole('button', { name: 'Save' })).toHaveAttribute('data-icon', 'mdi:content-save');
    expect(screen.getByRole('button', { name: 'Discard' })).toHaveAttribute('data-icon', 'mdi:close-circle-outline');
    expect(screen.getByRole('button', { name: 'Keep editing' })).not.toHaveAttribute('data-icon');
  });
});

// Owner (Task 30 fix round 1): a delete question is formatted, not one dense paragraph.
describe('ConfirmModal formatted parts', () => {
  it('shows the list, the notes and the link on their own lines', async () => {
    const { confirm } = await import('#lib/stores/confirmModal.ts');
    render(ConfirmModal);
    void confirm({
      title: 'Delete these 2 tiles?', message: '',
      list: ['"Plex" — Home › Main', '"Jellyfin" — Home › Media'],
      notes: ["There's no Undo."],
      link: { href: '/settings/global#backups', text: 'Which backups HOPS keeps' }
    });
    const items = await screen.findAllByRole('listitem');
    expect(items.map((li) => li.textContent)).toEqual(['"Plex" — Home › Main', '"Jellyfin" — Home › Media']);
    expect(screen.getByText("There's no Undo.").tagName).toBe('P');
    expect(screen.getByRole('link', { name: 'Which backups HOPS keeps' }).getAttribute('href')).toBe('/settings/global#backups');
  });
});
