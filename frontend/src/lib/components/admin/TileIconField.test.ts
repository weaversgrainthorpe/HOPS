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

// THE icon field (every place that sets an icon: tiles, folders, tabs, detectors, fingerprints, categories): its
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
