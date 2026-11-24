import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';

// The icon editor (tile, folder and tab dialogs): the × beside a picture is "No icon", and a
// picture deleted in the icon picker while this dialog uses it is said here, with the default icon.
const api = vi.hoisted(() => ({
	getIcons: vi.fn(),
	getIconCategories: vi.fn(),
	getIconUsage: vi.fn(),
	deleteIcon: vi.fn(),
	getIconWebAddresses: vi.fn(),
	copyIconIntoHops: vi.fn()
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
	api.getIconWebAddresses.mockResolvedValue({ addresses: [], running: false, fetchedAt: 'now' });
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

// Task 156: an icon still at another site's address (HOPS couldn't copy it in) is marked with why,
// never offered as an "online" picture; Retry copies it (one request) and the field uses the copy.
describe('TileIconField: an icon not copied into HOPS yet', () => {
	const WEB = 'https://cdn.example.invalid/logo.png';

	it('says why, and Retry copies it and uses the copy', async () => {
		api.getIconWebAddresses.mockResolvedValue({ addresses: [{ url: WEB, reason: 'no answer within 5 seconds', uses: [] }], running: false, fetchedAt: 'now' });
		api.copyIconIntoHops.mockResolvedValue({ copied: { [WEB]: '/icons/addr-1.png' }, failed: {} });
		render(TileIconField, { props: { iconUrl: WEB } });
		await waitFor(() =>
			expect(document.querySelector('[data-not-copied]')?.textContent).toContain("Not copied into HOPS yet: no answer within 5 seconds. It shows HOPS's generic icon until a copy works. Click Retry to copy it into HOPS now.")
		);
		expect(screen.getByTestId('icon-summary-text').textContent).toContain('Not copied into HOPS yet (from cdn.example.invalid)');
		// Task 166 (owner, NE17): never loaded from the other site: HOPS's generic icon is drawn instead.
		expect(screen.getByTestId('icon-summary-image').getAttribute('src')).toBe(GENERIC_ICON_PICTURE);
		expect(document.body.innerHTML).not.toContain('src="https://cdn.example.invalid');
		expect(document.body.textContent).not.toMatch(/Online only|Web image/);
		await fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
		await waitFor(() => expect(api.copyIconIntoHops).toHaveBeenCalledWith(WEB));
		await waitFor(() => expect(document.querySelector('[data-not-copied]')).toBeNull());
	});

	it('a failed Retry is said, and the mark stays', async () => {
		api.copyIconIntoHops.mockResolvedValue({ copied: {}, failed: { [WEB]: 'the site answered with an error (HTTP 404 Not Found)' } });
		render(TileIconField, { props: { iconUrl: WEB } });
		await fireEvent.click(await screen.findByRole('button', { name: 'Retry' }));
		await waitFor(() =>
			expect(screen.getByRole('alert').textContent).toBe(
				`Couldn't copy "${WEB}" into HOPS: the site answered with an error (HTTP 404 Not Found). Check that the address opens in your browser, then click Retry.`
			)
		);
		expect(document.querySelector('[data-not-copied]')?.textContent).toContain('Not copied into HOPS yet: the site answered with an error (HTTP 404 Not Found).');
	});
});

// Follow-up (nit): when why can't be read, it is said in one plain clause (no two colons in a row).
describe('TileIconField: why not known', () => {
	it("says HOPS couldn't be asked why", async () => {
		api.getIconWebAddresses.mockRejectedValue(new Error('HOPS is not answering'));
		render(TileIconField, { props: { iconUrl: 'https://cdn.example.invalid/x.png' } });
		await waitFor(() =>
			expect(document.querySelector('[data-not-copied]')?.textContent).toContain(
				"Not copied into HOPS yet: HOPS couldn't be asked why (HOPS is not answering). It shows HOPS's generic icon until a copy works. Click Retry to copy it into HOPS now."
			)
		);
		expect(document.querySelector('[data-not-copied]')?.textContent).not.toMatch(/: [^:]*: /);
	});
});
