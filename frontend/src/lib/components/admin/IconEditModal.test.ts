import { PICTURE_RIGHTS_HINT } from '$lib/icons/iconManage';
import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';

// The icon editor (tile, folder and tab dialogs): the × beside a picture is "No icon", and a
// picture deleted in the icon picker while this dialog uses it is said here, with the default icon.
const api = vi.hoisted(() => ({
	getIcons: vi.fn(),
	getIconCategories: vi.fn(),
	getIconUsage: vi.fn(),
	deleteIcon: vi.fn(),
	uploadIcon: vi.fn()
}));
vi.mock('$lib/utils/api', async () => ({
	...(await vi.importActual<object>('$lib/utils/api')),
	...api
}));
const names = vi.hoisted(() => ({ load: vi.fn() }));
vi.mock('$lib/icons/iconNames', () => ({ loadIconNames: names.load }));
vi.mock('$lib/stores/confirmModal', async () => ({
	...(await vi.importActual<object>('$lib/stores/confirmModal')),
	confirm: vi.fn().mockResolvedValue(true)
}));

import IconEditModal from './IconEditModal.svelte';
import { resetIconLibrary } from '$lib/icons/iconLibrary';

const cats = [{ id: 'uploads', name: 'Uploads', icon: 'mdi:cloud-upload-outline', order: -1, isPreset: true, createdAt: '' }];
const alpha = { id: 'ia', name: 'Alpha', icon: '', categoryId: 'uploads', imageUrl: '/icons/a.png', isPreset: false, createdAt: '' };

beforeEach(() => {
	resetIconLibrary();
	for (const f of Object.values(api)) f.mockReset();
	api.getIcons.mockResolvedValue([structuredClone(alpha)]);
	api.getIconCategories.mockResolvedValue(structuredClone(cats));
	api.getIconUsage.mockResolvedValue({ fetchedAt: 'now', icons: { ia: [{ kind: 'tile', name: 'Plex', dashboard: 'Home', dashboardId: 'd1', tab: 'Main' }] } });
	names.load.mockReset();
	names.load.mockResolvedValue({ suggest: [], known: new Set() });
});

function open() {
	const props = {
		iconUrl: '/icons/a.png',
		icon: '',
		onIconChange: vi.fn(),
		onIconUrlChange: vi.fn(),
		onIconBgColorChange: vi.fn(),
		onSave: vi.fn(),
		onClose: vi.fn()
	};
	render(IconEditModal, { props });
	return props;
}

describe('IconEditModal', () => {
	it('beside the picture is THE No icon button (labelled, never a bare ×), and it removes the icon', async () => {
		const p = open();
		const x = screen.getByRole('button', { name: 'No icon' });
		expect(x.textContent?.trim()).toBe('No icon');
		await fireEvent.click(x);
		expect(p.onIconUrlChange).toHaveBeenCalledWith(undefined);
		expect(p.onIconChange).toHaveBeenCalledWith(undefined);
		expect(screen.getByText("Or type an icon's name, for example mdi:server")).toBeTruthy();
	});

	it('the picture deleted in the picker: said here, and the default icon is used', async () => {
		api.deleteIcon.mockResolvedValue(undefined);
		const p = open();
		await fireEvent.click(screen.getByRole('button', { name: /Browse/ }));
		await screen.findByRole('button', { name: 'Choose Alpha' });
		await fireEvent.click(screen.getByRole('button', { name: 'Delete Alpha' }));
		const dlg = await screen.findByRole('dialog', { name: /^Delete ".*"\?$/ });
		api.getIcons.mockResolvedValue([]);
		await fireEvent.click(within(dlg).getByRole('button', { name: 'Delete anyway' }));
		await waitFor(() => expect(p.onIconUrlChange).toHaveBeenCalledWith(undefined));
		expect(p.onIconChange).toHaveBeenCalledWith(undefined);
		expect((await screen.findByTestId('icon-deleted-notice')).textContent).toContain('The icon "Alpha" was deleted from your icons, so this uses its default icon now');
		await fireEvent.click(within(screen.getByRole('dialog', { name: 'Choose an icon' })).getAllByRole('button', { name: 'Close' })[0]);
		// Typing a name (or the ×) means the admin moved on: the notice goes.
		await fireEvent.input(screen.getByRole('combobox'), { target: { value: 'mdi:server' } });
		await waitFor(() => expect(screen.queryByTestId('icon-deleted-notice')).toBeNull());
	});
});

describe('IconEditModal: Save keeps, Cancel throws away (tenet 5)', () => {
	it('has Cancel and Save; Save hands over the typed name then saves; Cancel and × only close', async () => {
		const p = open();
		const input = screen.getByRole('combobox');
		await fireEvent.input(input, { target: { value: 'mdi:server' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		expect(p.onIconChange).toHaveBeenCalledWith('mdi:server');
		expect(p.onSave).toHaveBeenCalledTimes(1);
		expect(p.onClose).not.toHaveBeenCalled();
	});
	it('Cancel closes without saving', async () => {
		const p = open();
		await fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
		expect(p.onClose).toHaveBeenCalledTimes(1);
		expect(p.onSave).not.toHaveBeenCalled();
	});
	it('says where an upload goes and where they are sorted, as plain text: no link to leave the edit by (Task 123)', () => {
		open();
		const hint = screen.getByTestId('icon-upload-hint');
		expect(hint.textContent).toContain('Uploads go into Your icons › Uploads. Sort them in Settings › Icons.');
		expect(hint.querySelector('a')).toBeNull();
		expect(screen.getAllByText(PICTURE_RIGHTS_HINT)).toHaveLength(1);
		expect(screen.getByTestId('picture-rights-hint').textContent).toBe(PICTURE_RIGHTS_HINT);
	});
});

describe('IconEditModal: Save waits for an upload (R10)', () => {
	it('while a picture uploads, Save is held (busy); it is pressable again when the upload ends', async () => {
		let finish!: (v: unknown) => void;
		api.uploadIcon.mockReturnValue(new Promise((r) => (finish = r)));
		open();
		const input = screen.getByLabelText('Upload custom icon image') as HTMLInputElement;
		const file = new File([new Uint8Array([137, 80, 78, 71])], 'pic.png', { type: 'image/png' });
		await fireEvent.change(input, { target: { files: [file] } });
		const save = screen.getByRole('button', { name: /Sav/ });
		await waitFor(() => expect((save as HTMLButtonElement).disabled).toBe(true));
		finish({ url: '/icons/p.png', name: 'pic' });
		await waitFor(() => expect((screen.getByRole('button', { name: /^Save$/ }) as HTMLButtonElement).disabled).toBe(false));
	});
});
