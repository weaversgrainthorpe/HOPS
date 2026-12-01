import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';

// The icon editor (tile, folder and tab dialogs): the × beside a picture is "No icon", and a
// picture deleted in the icon picker while this dialog uses it is said here, with the default icon.
const api = vi.hoisted(() => ({
	getIcons: vi.fn(),
	getIconCategories: vi.fn(),
	getIconUsage: vi.fn(),
	deleteIcon: vi.fn()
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

import TileIconField from './TileIconField.svelte';
import { resetIconLibrary } from '$lib/icons/iconLibrary';
import { GENERIC_ICON_PICTURE } from '$lib/utils/hopsPicture';

// THE icon field (every place that sets an icon: tiles, folders, tabs, detectors, categories): its
// icon dialog keeps its changes only on Save; Cancel, × and Escape throw them away (tenet 5).
beforeEach(() => {
	resetIconLibrary();
	for (const f of Object.values(api)) f.mockReset();
	api.getIcons.mockResolvedValue([]);
	api.getIconCategories.mockResolvedValue([]);
	api.getIconUsage.mockResolvedValue({ fetchedAt: 'now', icons: {} });
	names.load.mockReset();
	names.load.mockResolvedValue({ suggest: [], known: new Set(['mdi:server']) });
});

async function typeIn(value: string) {
	await fireEvent.click(screen.getByRole('button', { name: /Edit icon/ }));
	const dlg = await screen.findByRole('dialog', { name: 'Edit icon' });
	await fireEvent.input(within(dlg).getByRole('combobox'), { target: { value } });
	return dlg;
}

describe('TileIconField: the icon dialog changes the field only on Save', () => {
	it('Cancel keeps the old icon', async () => {
		render(TileIconField, { props: { icon: 'mdi:home' } });
		const dlg = await typeIn('mdi:server');
		await fireEvent.click(within(dlg).getByRole('button', { name: 'Cancel' }));
		await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
		expect(screen.getByTestId('icon-summary-text').textContent).toContain('mdi:home');
	});
	it('the × keeps the old icon', async () => {
		render(TileIconField, { props: { icon: 'mdi:home' } });
		const dlg = await typeIn('mdi:server');
		await fireEvent.click(within(dlg).getByRole('button', { name: 'Close' }));
		await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
		expect(screen.getByTestId('icon-summary-text').textContent).toContain('mdi:home');
	});
	it('Save takes the new icon', async () => {
		render(TileIconField, { props: { icon: 'mdi:home' } });
		const dlg = await typeIn('mdi:server');
		await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
		await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
		expect(screen.getByTestId('icon-summary-text').textContent).toContain('mdi:server');
	});
});

describe('TileIconField: a deleted picture is never kept (R2)', () => {
	const alpha = { id: 'ia', name: 'Alpha', icon: '', categoryId: 'uploads', imageUrl: '/icons/a.png', isPreset: false, createdAt: '' };
	const cats = [{ id: 'uploads', name: 'Uploads', icon: 'mdi:cloud-upload-outline', order: -1, isPreset: true, createdAt: '' }];
	for (const close of ['Cancel', 'Close', 'Escape'] as const) {
		it(`the picture the field holds, deleted in the picker, then ${close}: shown as missing with what to do, never the old picture`, async () => {
			api.getIcons.mockResolvedValue([structuredClone(alpha)]);
			api.getIconCategories.mockResolvedValue(structuredClone(cats));
			api.getIconUsage.mockResolvedValue({ fetchedAt: 'now', icons: { ia: [{ kind: 'tile', name: 'Plex', dashboard: 'Home', dashboardId: 'd1', tab: 'Main' }] } });
			api.deleteIcon.mockResolvedValue(undefined);
			render(TileIconField, { props: { iconUrl: '/icons/a.png' } });
			await fireEvent.click(screen.getByRole('button', { name: /Edit icon/ }));
			const dlg = await screen.findByRole('dialog', { name: 'Edit icon' });
			await fireEvent.click(within(dlg).getByRole('button', { name: /Browse/ }));
			await screen.findByRole('button', { name: 'Choose Alpha' });
			await fireEvent.click(screen.getByRole('button', { name: 'Delete Alpha' }));
			const del = await screen.findByRole('dialog', { name: /^Delete ".*"\?$/ });
			api.getIcons.mockResolvedValue([]);
			await fireEvent.click(within(del).getByRole('button', { name: 'Delete anyway' }));
			await screen.findByTestId('icon-deleted-notice');
			await fireEvent.click(within(screen.getByRole('dialog', { name: 'Choose an icon' })).getAllByRole('button', { name: 'Close' })[0]);
			const edit = screen.getByRole('dialog', { name: 'Edit icon' });
			if (close === 'Escape') await fireEvent.keyDown(edit, { key: 'Escape' });
			else await fireEvent.click(within(edit).getAllByRole('button', { name: close })[0]);
			await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Edit icon' })).toBeNull());
			expect(screen.queryByTestId('icon-summary-image')).toBeNull();
			expect(screen.getByTestId('icon-summary-text').textContent).toContain('Icon deleted');
			expect(screen.getByTestId('icon-deleted-note').textContent).toBe('That icon ("Alpha") was deleted. Choose another, or No icon.');
		});
	}
});

// Task 195: an icon at another site's address (put in by hand: HOPS copies them in or removes them only
// when older data arrives) is never shown, says so, and has no Retry (HOPS never tries again by itself).
describe('TileIconField: an icon at another site', () => {
	const WEB = 'https://cdn.example.invalid/logo.png';
	it('shows HOPS\'s generic icon and says what to do, with no Retry', async () => {
		render(TileIconField, { props: { iconUrl: WEB } });
		expect(screen.getByTestId('icon-outside-note').textContent).toContain(
			"This icon is a picture at a web address on another site, so it shows HOPS's generic icon and can't be saved. Click Edit icon and pick another, or copy the picture in with From address there."
		);
		expect(screen.getByTestId('icon-summary-image').getAttribute('src')).toBe(GENERIC_ICON_PICTURE);
		expect(document.body.innerHTML).not.toContain('src="https://cdn.example.invalid');
		expect(screen.queryByRole('button', { name: 'Retry' })).toBeNull();
		expect(document.body.textContent).not.toContain('Not copied into HOPS yet');
	});
});

// Phase 3.2b step 12 (controller ruling, 2026-12-01): a dashboard's tile, folder or tab holds ONE icon pointer. A new
// pick of a picture from the old picker (your icons, an upload, From address) is refused at once, in the picker, in
// one wording naming what is being edited, until phase 3.4 moves the picker over; nothing changes.
describe('TileIconField holding a dashboard pointer', () => {
	const alpha = { id: 'ia', name: 'Alpha', icon: '', categoryId: 'uploads', imageUrl: '/icons/a.png', isPreset: false, createdAt: '' };
	const cats = [{ id: 'uploads', name: 'Uploads', icon: 'mdi:cloud-upload-outline', order: -1, isPreset: true, createdAt: '' }];
	for (const what of ['this tile', 'this folder', 'this tab']) {
		it(`a new pick from your icons is refused at once for ${what}, saying what to do; the icon stays`, async () => {
			api.getIcons.mockResolvedValue([structuredClone(alpha)]);
			api.getIconCategories.mockResolvedValue(structuredClone(cats));
			render(TileIconField, { props: { holdsPointer: true, pointer: 'mdi:home', pointerFor: what } });
			await fireEvent.click(screen.getByRole('button', { name: /Edit icon/ }));
			const dlg = await screen.findByRole('dialog', { name: 'Edit icon' });
			await fireEvent.click(within(dlg).getByRole('button', { name: /Browse/ }));
			await fireEvent.click(await screen.findByRole('button', { name: 'Choose Alpha' }));
			const refusal = await screen.findByTestId('icon-pick-refusal');
			expect(refusal.textContent).toBe(`HOPS can't save that picture for ${what} yet. Pick one from Built-in icons, or click No icon.`);
			expect(refusal.getAttribute('role')).toBe('alert');
			// Nothing changed: the picker shows the old icon still, and Save keeps it.
			expect(screen.queryByRole('dialog', { name: 'Choose an icon' })).toBeNull();
			expect(within(dlg).queryByTestId('icon-edit-image-label')).toBeNull();
			await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
			await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Edit icon' })).toBeNull());
			expect(screen.getByTestId('icon-summary-text').textContent).toContain('mdi:home');
			expect(screen.queryByTestId('icon-summary-image')).toBeNull();
		});
	}
	it('a set icon is taken by its name, and the refusal goes once one is picked', async () => {
		render(TileIconField, { props: { holdsPointer: true, pointer: undefined, pointerFor: 'this tile' } });
		const dlg = await typeIn('mdi:server');
		expect(screen.queryByTestId('icon-pick-refusal')).toBeNull();
		await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
		await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
		expect(screen.getByTestId('icon-summary-text').textContent).toContain('mdi:server');
	});
});

// Review of R3.2b piece 3, #1: a pointer HOPS can't draw any more (an app icon gone at an upgrade, a picture of yours
// whose file is lost) is said, in every dialog, never shown as "Default icon" or "No icon"; and Save in Edit icon
// with nothing picked keeps it as it is.
describe('TileIconField holding a pointer HOPS can\'t draw', () => {
	for (const [what, emptyIsNoIcon] of [['this tile', false], ['this folder', true], ['this tab', true]] as const) {
		it(`${what}: the generic icon, "Icon missing" and where to fix it; a no-pick Save keeps the pointer`, async () => {
			render(TileIconField, { props: { holdsPointer: true, pointer: 'yours:404', pointerFor: what, emptyIsNoIcon } });
			expect(screen.getByTestId('icon-summary-text').textContent?.trim()).toBe('Icon missing');
			expect(screen.getByTestId('icon-missing-note').textContent).toBe(
				"HOPS doesn't have this icon any more, so its generic icon shows. Click Edit icon and pick another, or click No icon."
			);
			expect(screen.getByRole('button', { name: 'No icon' })).toBeTruthy();
			await fireEvent.click(screen.getByRole('button', { name: /Edit icon/ }));
			const dlg = await screen.findByRole('dialog', { name: 'Edit icon' });
			await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
			await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
			expect(screen.getByTestId('icon-summary-text').textContent?.trim()).toBe('Icon missing');
		});
	}
});
