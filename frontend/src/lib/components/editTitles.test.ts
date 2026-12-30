// Task 124 (owner, checklist BR5): every edit dialog's title names what it edits: "Edit tab: Home",
// "Edit folder: My homelab", "Edit tile: Jellyfin", "Edit note: About these tiles" (and "Edit
// dashboard: Sample" in DashboardEditModal.test.ts). A new thing says "New tile". A long name is cut
// with … (CSS) and its full text is in the title attribute; the dialog's accessible name is the
// whole visible title.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';
import { tick } from 'svelte';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import TabEditModal from './admin/TabEditModal.svelte';
import FolderEditModal from './editor/FolderEditModal.svelte';
import EntryEditModal from './admin/EntryEditModal.svelte';
import CategoryEditDialog from './admin/CategoryEditDialog.svelte';
import EditPictureDialog from './admin/EditPictureDialog.svelte';
import DetectorEditModal from './admin/DetectorEditModal.svelte';
import { createRawSnippet } from 'svelte';
import { editMode } from '#lib/stores/editMode.ts';
import { editTitle } from '#lib/utils/editTitle.ts';
import type { TileItem } from '#lib/types/index.ts';
import type { FolderItem } from '#lib/types/layout.ts';

beforeEach(() => editMode.set(true));
afterEach(() => editMode.set(false));

const LONG = 'A very long name for a thing that will never fit on one line of a dialog title bar at all';

const folder = (name: string): FolderItem => ({
  kind: 'folder', id: 'f1', name, folder: { open: true, contentSize: 'medium', items: [], showTitle: true, stopsStatusChecks: false }, size: 'medium',
  placement: { x: 0, y: 0, w: 12, h: 8 }
});
const tile = (extra: Partial<TileItem> = {}): TileItem =>
  ({ id: 'e1', name: 'Jellyfin', link: { url: 'http://jellyfin.example.lan', statusCheck: false }, icon: 'mdi:lan', size: 'medium', ...extra }) as TileItem;

/** The title heading: its text, and the title attribute of the cut part (the name). */
function heading(dialogName: string) {
  const dlg = screen.getByRole('dialog', { name: dialogName });
  const h = dlg.querySelector('h2')!;
  return { text: h.textContent!.replace(/\s+/g, ' ').trim(), name: h.querySelector('.title-text') };
}

describe('editTitle', () => {
  it('is "Edit <kind>: <name>", "New <kind>" for a new thing, and "Edit <kind>" for one with no name', () => {
    expect(editTitle('dashboard', 'Sample')).toEqual({ title: 'Edit dashboard', titleName: 'Sample' });
    expect(editTitle('tab', '  Home ')).toEqual({ title: 'Edit tab', titleName: 'Home' });
    expect(editTitle('tile', 'Jellyfin', true)).toEqual({ title: 'New tile' });
    expect(editTitle('note', '')).toEqual({ title: 'Edit note' });
    expect(editTitle('folder', undefined)).toEqual({ title: 'Edit folder' });
  });
});

describe('each edit dialog names what it edits', () => {
  it('the tab dialog: "Edit tab: Home", and "New tab" for a new one', () => {
    const { unmount } = render(TabEditModal, { tabName: 'Home', onSave: vi.fn(), onCancel: vi.fn() });
    expect(heading('Edit tab: Home').text).toBe('Edit tab: Home');
    unmount();
    render(TabEditModal, { tabName: '', onSave: vi.fn(), onCancel: vi.fn() });
    const h = heading('New tab');
    expect(h.text).toBe('New tab');
    expect(h.name).toBeNull();
  });

  it('the folder dialog: "Edit folder: My homelab", and "New folder" for a new one', () => {
    const { unmount } = render(FolderEditModal, { folder: folder('My homelab'), onSave: vi.fn(), onCancel: vi.fn() });
    expect(heading('Edit folder: My homelab').text).toBe('Edit folder: My homelab');
    unmount();
    render(FolderEditModal, { folder: folder('New folder'), isNew: true, onSave: vi.fn(), onCancel: vi.fn() });
    expect(heading('New folder').text).toBe('New folder');
  });

  it('the tile dialog: "Edit tile: Jellyfin", "Edit note: …" for a note, "New tile" for a new one', () => {
    let r = render(EntryEditModal, { entry: tile(), onSave: vi.fn(), onCancel: vi.fn() });
    expect(heading('Edit tile: Jellyfin').text).toBe('Edit tile: Jellyfin');
    r.unmount();
    r = render(EntryEditModal, { entry: tile({ kind: 'note', name: 'About these tiles' }), onSave: vi.fn(), onCancel: vi.fn() });
    expect(heading('Edit note: About these tiles').text).toBe('Edit note: About these tiles');
    r.unmount();
    r = render(EntryEditModal, { entry: tile({ kind: 'script', name: 'Restart Plex' }), onSave: vi.fn(), onCancel: vi.fn() });
    expect(heading('Edit tile: Restart Plex').text).toBe('Edit tile: Restart Plex');
    r.unmount();
    render(EntryEditModal, { entry: tile({ id: '', name: '' }), onSave: vi.fn(), onCancel: vi.fn() });
    expect(heading('New tile').text).toBe('New tile');
  });

  it('a Discovery row: "Edit the tile to add: <its name>"', () => {
    render(EntryEditModal, { entry: tile({ id: '', name: 'Proxmox' }), forRow: true, onSave: vi.fn(), onCancel: vi.fn() });
    expect(heading('Edit the tile to add: Proxmox').text).toBe('Edit the tile to add: Proxmox');
  });

  it('the title stays the name the dialog opened with while the Name field is edited', async () => {
    render(EntryEditModal, { entry: tile(), onSave: vi.fn(), onCancel: vi.fn() });
    await fireEvent.input(screen.getByLabelText(/^Name/), { target: { value: 'Something else' } });
    await tick();
    expect(heading('Edit tile: Jellyfin').text).toBe('Edit tile: Jellyfin');
  });

  it('a long name: the whole name in the accessible name and in the title attribute; the line is cut with …', () => {
    render(FolderEditModal, { folder: folder(LONG), onSave: vi.fn(), onCancel: vi.fn() });
    const h = heading(`Edit folder: ${LONG}`);
    expect(h.text).toBe(`Edit folder: ${LONG}`);
    expect(h.name).not.toBeNull();
    expect(h.name!.getAttribute('title')).toBe(LONG);
    // jsdom doesn't apply text-overflow, so the rule itself is read from Modal.svelte.
    const modal = readFileSync(resolve(process.cwd(), 'src/lib/components/shared/Modal.svelte'), 'utf8');
    const rule = modal.match(/\.title-text\s*\{([^}]*)\}/)?.[1] ?? '';
    expect(rule).toMatch(/text-overflow:\s*ellipsis/);
    expect(rule).toMatch(/white-space:\s*nowrap/);
    expect(rule).toMatch(/overflow:\s*hidden/);
    expect(rule).toMatch(/min-width:\s*0/);
  });
});

// Fix round 1: the category, picture (icon and background) and detector dialogs follow the same pattern.
describe('the other edit dialogs name what they edit too', () => {
  const preview = createRawSnippet(() => ({ render: () => '<div></div>' }));
  const picture = (noun: 'icon' | 'background', name: string) =>
    render(EditPictureDialog, { id: 'pic', noun, name, category: 'c1', categories: [{ id: 'c1', name: 'Servers' }], preview, facts: '', save: vi.fn(), onclose: vi.fn() });

  it('a category: "Edit category: Servers", the full name in the title attribute', () => {
    render(CategoryEditDialog, { category: { id: 'c1', name: 'Servers' }, takenNames: [], kind: 'icon', save: vi.fn(), reload: vi.fn(), onclose: vi.fn() });
    const h = heading('Edit category: Servers');
    expect(h.text).toBe('Edit category: Servers');
    expect(h.name!.getAttribute('title')).toBe('Servers');
  });

  it('an icon and a background picture: "Edit icon: plex", "Edit background: <long name>"', () => {
    const { unmount } = picture('icon', 'plex');
    expect(heading('Edit icon: plex').text).toBe('Edit icon: plex');
    unmount();
    picture('background', LONG);
    const h = heading(`Edit background: ${LONG}`);
    expect(h.text).toBe(`Edit background: ${LONG}`);
    expect(h.name!.getAttribute('title')).toBe(LONG);
  });

  it('a detector: yours, a built-in one, a built-in one you changed, and a new one', () => {
    const det = (extra: Record<string, unknown>) =>
      ({ ref: 'yours:1', name: 'Lab app', builtIn: false, changed: false, enabled: true, category: '', ports: [], rules: {}, ...extra }) as never;
    // The title is always "Edit detector: <name>"; built-in or changed is a line at the top of the body.
    const cases: [Record<string, unknown> | null, string, string | null][] = [
      [{}, 'Edit detector: Lab app', null],
      [{ ref: 'core/proxmox', name: 'Proxmox', builtIn: true }, 'Edit detector: Proxmox',
        'This is a built-in detector. Saving keeps your changes as your own copy of it. Ticking or unticking On alone only switches it on or off.'],
      [{ ref: 'core/proxmox', name: 'Proxmox', builtIn: true, changed: true }, 'Edit detector: Proxmox',
        "You've changed this built-in detector. Reset to built-in, on the Detectors list, puts back HOPS's version."],
      [null, 'New detector', null]
    ];
    for (const [extra, title, note] of cases) {
      const r = render(DetectorEditModal, { detector: extra ? det(extra) : null, onSave: vi.fn(), onCancel: vi.fn() });
      expect(heading(title).text).toBe(title);
      expect(screen.queryByTestId('detector-built-in-note')?.textContent ?? null).toBe(note);
      r.unmount();
    }
  });
});

