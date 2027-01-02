import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';

// The icon editor (tile, folder and tab dialogs): the × beside a picture is "No icon", and a
// picture deleted in the icon picker while this dialog uses it is said here, with the default icon.
// The picker draws the server's one list (rework 3.4): the fake server holds `rows`; its search is the name.
const server = vi.hoisted(() => ({ rows: [] as import('#lib/generated/wire.ts').PictureRow[] }));
const api = vi.hoisted(() => ({
	getPictureList: vi.fn(),
	getPictureUsage: vi.fn(),
	deletePicture: vi.fn()
}));
vi.mock('#lib/utils/api.ts', async () => ({
	...(await vi.importActual<object>('#lib/utils/api.ts')),
	...api
}));
const names = vi.hoisted(() => ({ load: vi.fn() }));
vi.mock('#lib/icons/iconNames.ts', () => ({ loadIconNames: names.load }));
vi.mock('#lib/stores/confirmModal.ts', async () => ({
	...(await vi.importActual<object>('#lib/stores/confirmModal.ts')),
	confirm: vi.fn().mockResolvedValue(true)
}));

import TileIconField from './TileIconField.svelte';
import type { PageIconChoice } from '#lib/icons/iconPointer.ts';
import { narrowRows, pictureList, pictureRow, pictureUsage } from '../../../test/pictureListFixture';

/** One of yours on the fake server: an upload in Uploads, its file at /pictures/1.png. */
const alpha = pictureRow('yours:1', 'Alpha');

// THE icon field (every place that sets an icon: tiles, folders, tabs, detectors, categories): its
// icon dialog keeps its changes only on Save; Cancel, × and Escape throw them away (tenet 5).
beforeEach(() => {
	for (const f of Object.values(api)) f.mockReset();
	server.rows = [];
	api.getPictureList.mockImplementation(async (_kind: string, ask = {}) => pictureList(narrowRows(server.rows, ask)));
	api.getPictureUsage.mockResolvedValue(pictureUsage());
	names.load.mockReset();
	names.load.mockResolvedValue({ suggest: [], known: new Set(['mdi:server']) });
});

async function typeIn(value: string) {
	await fireEvent.click(screen.getByRole('button', { name: /Edit icon/ }));
	const dlg = await screen.findByRole('dialog', { name: 'Edit icon' });
	await fireEvent.input(within(dlg).getByRole('combobox'), { target: { value } });
	return dlg;
}

// Task 9.98 (F6): a built-in icon is named in words, never by its code ("mdi:…").
describe('TileIconField: a built-in icon is named in words', () => {
	const said = () => screen.getByTestId('icon-summary-text').textContent?.trim();
	it('a remote script tile\'s own icon', () => {
		render(TileIconField, { props: { pointer: 'mdi:script-text-play-outline', pointerFor: 'this tile' } });
		expect(said()).toBe('Built-in icon: script text play outline');
	});
	it('one from a set HOPS doesn\'t include is never called built-in: missing, and the note says why', () => {
		const { container } = render(TileIconField, { props: { pointer: 'lucide:hard-drive', pointerFor: 'this tile' } });
		expect(said()).toBe('Icon missing');
		expect(screen.getByTestId('icon-set-not-included').textContent).toContain('"hard drive" is from an icon set HOPS doesn\'t include');
		expect(container.textContent).not.toContain('lucide:');
	});
});

describe('TileIconField: the icon dialog changes the field only on Save', () => {
	it('Cancel keeps the old icon', async () => {
		render(TileIconField, { props: { pointer: 'mdi:home' } });
		const dlg = await typeIn('mdi:server');
		await fireEvent.click(within(dlg).getByRole('button', { name: 'Cancel' }));
		await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
		expect(screen.getByTestId('icon-summary-text').textContent).toContain('Built-in icon: home');
	});
	it('the × keeps the old icon', async () => {
		render(TileIconField, { props: { pointer: 'mdi:home' } });
		const dlg = await typeIn('mdi:server');
		await fireEvent.click(within(dlg).getByRole('button', { name: 'Close' }));
		await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
		expect(screen.getByTestId('icon-summary-text').textContent).toContain('Built-in icon: home');
	});
	it('Save takes the new icon', async () => {
		render(TileIconField, { props: { pointer: 'mdi:home' } });
		const dlg = await typeIn('mdi:server');
		await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
		await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
		expect(screen.getByTestId('icon-summary-text').textContent).toContain('Built-in icon: server');
	});
});

// The icon editor's No icon is the field's own No icon: one name, one result (tenet 12).
describe('TileIconField: No icon in the icon editor', () => {
	async function noIconInEditor() {
		await fireEvent.click(screen.getByRole('button', { name: /Edit icon/ }));
		const dlg = await screen.findByRole('dialog', { name: 'Edit icon' });
		await fireEvent.click(within(dlg).getByRole('button', { name: 'No icon' }));
		return dlg;
	}
	async function press(dlg: HTMLElement, name: string) {
		await fireEvent.click(within(dlg).getByRole('button', { name }));
		await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
	}
	const words = () => screen.getByTestId('icon-summary-text').textContent?.trim();
	const found = 'data:image/png;base64,iVBORw0KGgo=';
	const page = { address: '/api/discovery/scan/results/5/page-icon', notShown: 'Not held.', notLoaded: 'Not loaded.' };
	const TILE = 'No icon (name and description only)';

	for (const [what, props] of [
		['a tile with one of your icons', { pointer: 'yours:1', entry: alpha.entry }],
		["a tile offered the page's own icon", { found }],
		["a Discovery result's Edit… with the page's own icon", { pointer: 'page', page, emptyPointer: 'page' }]
	] as const) {
		it(`${what}: Save gives a tile with no icon, never another icon`, async () => {
			render(TileIconField, { props: { pointerFor: 'this tile', ...props } });
			await press(await noIconInEditor(), 'Save');
			expect(words()).toBe(TILE);
			expect(screen.queryByTestId('icon-summary-image')).toBeNull();
		});
	}

	it('Cancel keeps the icon', async () => {
		render(TileIconField, { props: { pointerFor: 'this tile', pointer: 'yours:1', entry: alpha.entry } });
		await press(await noIconInEditor(), 'Cancel');
		expect(words()).toBe('Your icon: Alpha');
	});

	it('an icon typed after No icon is the one kept', async () => {
		render(TileIconField, { props: { pointerFor: 'this tile', pointer: 'yours:1', entry: alpha.entry } });
		const dlg = await noIconInEditor();
		await fireEvent.input(within(dlg).getByRole('combobox'), { target: { value: 'mdi:server' } });
		await press(dlg, 'Save');
		expect(words()).toBe('Built-in icon: server');
	});
});

// An address lookup can bring an icon while the icon editor is open: Save keeps what the admin changed there, and
// leaves the icon alone when they changed none.
describe('TileIconField: an icon found while the icon editor is open', () => {
	async function openThenFind(start: Record<string, unknown>) {
		const { rerender } = render(TileIconField, { props: { pointerFor: 'this tile', ...start } });
		await fireEvent.click(screen.getByRole('button', { name: /Edit icon/ }));
		const dlg = await screen.findByRole('dialog', { name: 'Edit icon' });
		await rerender({ pointer: 'app:plex' });
		return dlg;
	}
	const words = () => screen.getByTestId('icon-summary-text').textContent;

	for (const [what, start] of [['no icon chosen', {}], ['an app icon', { pointer: 'app:sonarr' }]] as const) {
		it(`opened with ${what}: Save with no icon picked keeps the found one`, async () => {
			const dlg = await openThenFind(start);
			await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
			await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
			expect(words()).toMatch(/plex/i);
		});
	}

	it('an icon picked there wins over the found one', async () => {
		const dlg = await openThenFind({});
		await fireEvent.input(within(dlg).getByRole('combobox'), { target: { value: 'mdi:server' } });
		await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
		await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
		expect(words()).toContain('Built-in icon: server');
	});
});

describe('TileIconField: a deleted picture is never kept (R2)', () => {
	for (const close of ['Cancel', 'Close', 'Escape'] as const) {
		it(`the picture the field holds, deleted in the picker, then ${close}: shown as missing with what to do, never the old picture`, async () => {
			server.rows = [structuredClone(alpha)];
			api.getPictureUsage.mockResolvedValue(pictureUsage({ 'yours:1': [{ kind: 'tile', id: 't1', name: 'Plex', dashboard: 'Home', dashboardId: 'd1', tab: 'Main' }] }));
			api.deletePicture.mockResolvedValue({ message: 'Deleted "Alpha".', changed: 1 });
			render(TileIconField, { props: { pointer: 'yours:1', entry: alpha.entry, pointerFor: 'this tile' } });
			await fireEvent.click(screen.getByRole('button', { name: /Edit icon/ }));
			const dlg = await screen.findByRole('dialog', { name: 'Edit icon' });
			await fireEvent.click(within(dlg).getByRole('button', { name: /Browse/ }));
			await screen.findByRole('button', { name: 'Choose Alpha' });
			await fireEvent.click(screen.getByRole('button', { name: 'Delete Alpha' }));
			const del = await screen.findByRole('dialog', { name: /^Delete ".*"\?$/ });
			server.rows = [];
			await fireEvent.click(within(del).getByRole('button', { name: 'Delete anyway' }));
			await screen.findByTestId('icon-deleted-notice');
			await fireEvent.click(within(screen.getByRole('dialog', { name: 'Choose an icon' })).getAllByRole('button', { name: 'Close' })[0]);
			const edit = screen.getByRole('dialog', { name: 'Edit icon' });
			if (close === 'Escape') await fireEvent.keyDown(edit, { key: 'Escape' });
			else await fireEvent.click(within(edit).getAllByRole('button', { name: close })[0]);
			await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Edit icon' })).toBeNull());
			expect(screen.queryByTestId('icon-summary-image')).toBeNull();
			expect(screen.getByTestId('icon-summary-text').textContent).toContain('Icon deleted');
			expect(screen.getByTestId('icon-deleted-note').textContent).toBe('That icon ("Alpha") was deleted, so this tile shows its default icon. Click Edit icon and pick another, or click No icon.');
			expect(screen.getByRole('button', { name: 'No icon' })).toBeTruthy();
		});
	}
});

// A message never names a button that isn't there (R5): where an empty icon is no icon, No icon isn't offered.
describe('TileIconField: a deleted picture where nothing chosen means no icon', () => {
	it('a folder: it has no icon now, in the icon editor and after it, and what to click to give it one', async () => {
		server.rows = [structuredClone(alpha)];
		api.getPictureUsage.mockResolvedValue(pictureUsage({ 'yours:1': [{ kind: 'folder', id: 'f1', name: 'Media', dashboard: 'Home', dashboardId: 'd1', tab: 'Main' }] }));
		api.deletePicture.mockResolvedValue({ message: 'Deleted "Alpha".', changed: 1 });
		render(TileIconField, { props: { pointer: 'yours:1', entry: alpha.entry, pointerFor: 'this folder', emptyIsNoIcon: true } });
		await fireEvent.click(screen.getByRole('button', { name: /Edit icon/ }));
		const edit = await screen.findByRole('dialog', { name: 'Edit icon' });
		await fireEvent.click(within(edit).getByRole('button', { name: /Browse/ }));
		await fireEvent.click(await screen.findByRole('button', { name: 'Delete Alpha' }));
		const del = await screen.findByRole('dialog', { name: /^Delete ".*"\?$/ });
		server.rows = [];
		await fireEvent.click(within(del).getByRole('button', { name: 'Delete anyway' }));
		expect((await screen.findByTestId('icon-deleted-notice')).textContent).toBe(
			'The icon "Alpha" was deleted from your icons, so this has no icon now. Choose another icon if you want one.'
		);
		await fireEvent.click(within(screen.getByRole('dialog', { name: 'Choose an icon' })).getAllByRole('button', { name: 'Close' })[0]);
		await fireEvent.click(within(edit).getByRole('button', { name: 'Cancel' }));
		await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Edit icon' })).toBeNull());
		expect(screen.getByTestId('icon-deleted-note').textContent).toBe(
			'That icon ("Alpha") was deleted, so this folder has no icon now. To give it one, click Choose an icon.'
		);
		expect(screen.getByRole('button', { name: /Choose an icon/ })).toBeTruthy();
		expect(screen.queryByRole('button', { name: 'No icon' })).toBeNull();
	});
});

// R25-1: where the field has another icon to fall back to, it isn't "default" or none that shows, and the notes say which.
describe('TileIconField: a deleted picture where another icon takes its place', () => {
	const found = 'data:image/png;base64,iVBORw0KGgo=';
	const page = { address: '/api/discovery/scan/results/5/page-icon', notShown: 'Not held.', notLoaded: 'Not loaded.' };
	/**
	 * Edit icon, Browse, Alpha deleted there (picked first when `pick`), and the picker closed: back in Edit icon.
	 * `inUse` false: Alpha isn't the icon Edit icon holds, so no note is waited for.
	 */
	async function deleteAlpha(pick = false, inUse = true) {
		server.rows = [structuredClone(alpha)];
		api.getPictureUsage.mockResolvedValue(pictureUsage({ 'yours:1': [{ kind: 'tile', id: 't1', name: 'Plex', dashboard: 'Home', dashboardId: 'd1', tab: 'Main' }] }));
		api.deletePicture.mockResolvedValue({ message: 'Deleted "Alpha".', changed: 1 });
		await fireEvent.click(screen.getByRole('button', { name: /Edit icon/ }));
		const edit = await screen.findByRole('dialog', { name: 'Edit icon' });
		if (pick) {
			await fireEvent.click(within(edit).getByRole('button', { name: /Browse/ }));
			await fireEvent.click(await screen.findByRole('button', { name: 'Choose Alpha' }));
		}
		await fireEvent.click(within(edit).getByRole('button', { name: /Browse/ }));
		await fireEvent.click(await screen.findByRole('button', { name: 'Delete Alpha' }));
		const del = await screen.findByRole('dialog', { name: /^Delete ".*"\?$/ });
		server.rows = [];
		await fireEvent.click(within(del).getByRole('button', { name: 'Delete anyway' }));
		if (inUse) await screen.findByTestId('icon-deleted-notice');
		else await waitFor(() => expect(screen.queryByRole('button', { name: 'Delete Alpha' })).toBeNull());
		await fireEvent.click(within(screen.getByRole('dialog', { name: 'Choose an icon' })).getAllByRole('button', { name: 'Close' })[0]);
		return edit;
	}
	async function leave(edit: HTMLElement, by: string) {
		await fireEvent.click(within(edit).getByRole('button', { name: by }));
		await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Edit icon' })).toBeNull());
	}
	const cases = [
		["a Discovery result's tile, with the icon HOPS found", { emptyPointer: 'mdi:server', page }, 'this tile', 'the icon HOPS found for it', 'Built-in icon: server'],
		["a Discovery result's tile, with its site's own icon", { emptyPointer: 'page', page }, 'this tile', "the page's own icon", "The page's own icon"],
		// R26-1: HOPS's icon for it was one of yours (a detector's), and is the very one deleted.
		["a Discovery result's tile, with its site's own icon, where the icon HOPS found is the one deleted", { emptyPointer: 'yours:1', page }, 'this tile', "the page's own icon", "The page's own icon"],
		['a tile with the icon found on its page', { found }, 'this tile', "the page's own icon", "The page's own icon"],
		['a detector with the icon found on the page', { found, emptyIsNoIcon: true }, 'this detector', "the page's own icon", "The page's own icon"]
	] as const;
	for (const [what, props, pointerFor, words, shown] of cases)
		for (const by of ['Save', 'Cancel']) {
			it(`${what}: the notes say so, in Edit icon and after its ${by}, and that icon is drawn`, async () => {
				render(TileIconField, { props: { pointer: 'yours:1', entry: alpha.entry, pointerFor, ...props } });
				const edit = await deleteAlpha();
				expect(screen.getByTestId('icon-deleted-notice').textContent).toBe(`The icon "Alpha" was deleted from your icons, so this now gets ${words}. Choose another icon if you want one.`);
				await leave(edit, by);
				expect(screen.getByTestId('icon-deleted-note').textContent).toBe(`That icon ("Alpha") was deleted, so ${pointerFor} gets ${words}. To change that, click Edit icon and pick another, or click No icon.`);
				expect(screen.getByTestId('icon-summary-text').textContent?.trim()).toBe(shown);
				// The buttons it names are there, and No icon is an answer to it: the note goes.
				expect(screen.getByRole('button', { name: /Edit icon/ })).toBeTruthy();
				await fireEvent.click(screen.getByRole('button', { name: 'No icon' }));
				expect(screen.queryByTestId('icon-deleted-note')).toBeNull();
				expect(screen.getByTestId('icon-summary-text').textContent).toContain('No icon');
			});
		}

	for (const by of ['Save', 'Cancel']) {
		it(`the icon HOPS found for a Discovery result is the one deleted, and its site has none: the default icon, in the notes and after ${by} (R26-1)`, async () => {
			render(TileIconField, { props: { pointer: 'yours:1', entry: alpha.entry, pointerFor: 'this tile', emptyPointer: 'yours:1' } });
			const edit = await deleteAlpha();
			expect(screen.getByTestId('icon-deleted-notice').textContent).toBe('The icon "Alpha" was deleted from your icons, so this uses its default icon now. Choose another icon if you want one.');
			await leave(edit, by);
			expect(screen.getByTestId('icon-deleted-note').textContent).toContain('That icon ("Alpha") was deleted, so this tile shows its default icon.');
			expect(screen.getByTestId('icon-summary-text').textContent).toContain('Icon deleted');
		});
	}

	it('the icon HOPS found for a Discovery result deleted while another is chosen: a name cleared by hand never brings it back (R26-1)', async () => {
		render(TileIconField, { props: { pointer: 'mdi:home', pointerFor: 'this tile', emptyPointer: 'yours:1', page } });
		const edit = await deleteAlpha(false, false);
		await fireEvent.input(within(edit).getByRole('combobox'), { target: { value: '' } });
		await leave(edit, 'Save');
		expect(screen.getByTestId('icon-summary-text').textContent?.trim()).toBe("The page's own icon");
		expect(screen.queryByTestId('icon-missing-note')).toBeNull();
	});

	it('the same icon chosen by hand is a choice: the note goes', async () => {
		render(TileIconField, { props: { pointer: 'yours:1', entry: alpha.entry, pointerFor: 'this tile', emptyPointer: 'mdi:server', page } });
		const edit = await deleteAlpha();
		await fireEvent.input(within(edit).getByRole('combobox'), { target: { value: 'mdi:server' } });
		await leave(edit, 'Save');
		expect(screen.getByTestId('icon-summary-text').textContent).toContain('Built-in icon: server');
		expect(screen.queryByTestId('icon-deleted-note')).toBeNull();
	});

	it('an icon only picked in Edit icon, then deleted there: its note says what Save leaves too', async () => {
		render(TileIconField, { props: { pointer: 'mdi:home', pointerFor: 'this tile', found } });
		const edit = await deleteAlpha(true);
		expect(screen.getByTestId('icon-deleted-notice').textContent).toContain("so this now gets the page's own icon.");
		await leave(edit, 'Save');
		expect(screen.getByTestId('icon-summary-text').textContent?.trim()).toBe("The page's own icon");
	});
});

describe('TileIconField: a name typed instead of the icon in use (A24-9)', () => {
	it('Browse marks nothing Chosen, and deleting the old icon there leaves the typed name, which Save keeps', async () => {
		server.rows = [structuredClone(alpha)];
		api.getPictureUsage.mockResolvedValue(pictureUsage({ 'yours:1': [{ kind: 'tile', id: 't1', name: 'Plex', dashboard: 'Home', dashboardId: 'd1', tab: 'Main' }] }));
		api.deletePicture.mockResolvedValue({ message: 'Deleted "Alpha".', changed: 1 });
		render(TileIconField, { props: { pointer: 'yours:1', entry: alpha.entry, pointerFor: 'this tile' } });
		const dlg = await typeIn('mdi:server');
		await fireEvent.click(within(dlg).getByRole('button', { name: /Browse/ }));
		await screen.findByRole('button', { name: 'Choose Alpha' });
		expect(document.querySelector('[data-chosen]')).toBeNull();
		await fireEvent.click(screen.getByRole('button', { name: 'Delete Alpha' }));
		const del = await screen.findByRole('dialog', { name: /^Delete ".*"\?$/ });
		server.rows = [];
		await fireEvent.click(within(del).getByRole('button', { name: 'Delete anyway' }));
		await waitFor(() => expect(screen.queryByRole('button', { name: 'Choose Alpha' })).toBeNull());
		await fireEvent.click(within(screen.getByRole('dialog', { name: 'Choose an icon' })).getAllByRole('button', { name: 'Close' })[0]);
		expect((within(dlg).getByRole('combobox') as HTMLInputElement).value).toBe('mdi:server');
		expect(screen.queryByTestId('icon-deleted-notice')).toBeNull();
		await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
		await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Edit icon' })).toBeNull());
		expect(screen.getByTestId('icon-summary-text').textContent).toContain('Built-in icon: server');
	});
});

// Phase 3.2b step 12 (controller ruling, 2026-12-01): a dashboard's tile, folder or tab holds ONE icon pointer. Rework
// 3.4 (owner ruling): the picker gives a pointer, so a pick of one of yours from the picker is used as its pointer
// (`yours:<id>`, with its entry), at once.
describe('TileIconField holding a dashboard pointer', () => {
	for (const what of ['this tile', 'this folder', 'this tab']) {
		it(`a new pick from your icons is used as its pointer for ${what}; Save keeps it`, async () => {
			server.rows = [structuredClone(alpha)];
			render(TileIconField, { props: { pointer: 'mdi:home', pointerFor: what } });
			await fireEvent.click(screen.getByRole('button', { name: /Edit icon/ }));
			const dlg = await screen.findByRole('dialog', { name: 'Edit icon' });
			await fireEvent.click(within(dlg).getByRole('button', { name: /Browse/ }));
			await fireEvent.click(await screen.findByRole('button', { name: 'Choose Alpha' }));
			// The picker closes and the dialog shows the picked picture.
			await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Choose an icon' })).toBeNull());
			expect(within(dlg).getByTestId('icon-edit-image-label').textContent).toBe('Your icon: Alpha');
			await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
			await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Edit icon' })).toBeNull());
			// The field draws the pointer yours:1 from the picked row's entry: its picture, named.
			expect(screen.getByTestId('icon-summary-text').textContent?.trim()).toBe('Your icon: Alpha');
			expect(screen.getByTestId('icon-summary-image').getAttribute('src')).toBe('/pictures/1.png');
		});
	}
	it('a set icon is taken by its name', async () => {
		render(TileIconField, { props: { pointer: undefined, pointerFor: 'this tile' } });
		const dlg = await typeIn('mdi:server');
		await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
		await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
		expect(screen.getByTestId('icon-summary-text').textContent).toContain('Built-in icon: server');
	});
});

// Review of R3.2b piece 3, #1: a pointer HOPS can't draw any more (an app icon gone at an upgrade, a picture of yours
// whose file is lost) is said, in every dialog, never shown as "Default icon" or "No icon"; and Save in Edit icon
// with nothing picked keeps it as it is.
describe('TileIconField holding a pointer HOPS can\'t draw', () => {
	for (const [what, emptyIsNoIcon] of [['this tile', false], ['this folder', true], ['this tab', true]] as const) {
		it(`${what}: the plain icon, "Icon missing" and where to fix it; a no-pick Save keeps the pointer`, async () => {
			render(TileIconField, { props: { pointer: 'yours:404', pointerFor: what, emptyIsNoIcon } });
			expect(screen.getByTestId('icon-summary-text').textContent?.trim()).toBe('Icon missing');
			expect(screen.getByTestId('icon-missing-note').textContent).toBe(
				"HOPS doesn't have this icon any more, so its plain icon shows. Click Edit icon and pick another, or click No icon."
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

// Phase 3.7b b17: a Discovery result's Edit… holds its icon as a pointer too, where "page" is the site's own page
// icon: drawn from the copy HOPS holds (HOPS's own address, never the site's: R1), else its words say why none shows.
describe("TileIconField: a Discovery result's page icon", () => {
	const held = { address: '/api/discovery/scan/results/5/page-icon', notShown: 'Not held.', notLoaded: 'Not loaded.' };
	const notHeld = { notShown: 'Not held.', notLoaded: 'Not loaded.' };
	const props = (pointer: string | undefined, page: PageIconChoice) => ({ pointer, pointerFor: 'this tile', page });

	it("chosen and held: the held picture, named as the page's own, with nothing to choose it again", () => {
		render(TileIconField, { props: props('page', held) });
		expect(screen.getByTestId('icon-summary-text').textContent?.trim()).toBe("The page's own icon");
		expect(screen.getByTestId('icon-summary-image').getAttribute('src')).toBe(held.address);
		expect(screen.queryByTestId('page-icon-note')).toBeNull();
		expect(screen.queryByRole('button', { name: "Use the page's own icon" })).toBeNull();
		expect(screen.getByRole('button', { name: 'No icon' })).toBeTruthy();
	});

	it("chosen but not held: no picture, and the words say why", () => {
		render(TileIconField, { props: props('page', notHeld) });
		expect(screen.getByTestId('icon-summary-text').textContent?.trim()).toBe("The page's own icon");
		expect(screen.queryByTestId('icon-summary-image')).toBeNull();
		expect(screen.getByTestId('page-icon-note').textContent).toBe('Not held.');
	});

	it("a held picture that doesn't load says so", async () => {
		render(TileIconField, { props: props('page', held) });
		await fireEvent.error(screen.getByTestId('icon-summary-image'));
		expect(screen.getByTestId('page-icon-note').textContent).toBe('Not loaded.');
	});

	it("another icon chosen: Use the page's own icon chooses it again", async () => {
		render(TileIconField, { props: props('mdi:server', held) });
		expect(screen.getByTestId('icon-summary-text').textContent).toContain('Built-in icon: server');
		await fireEvent.click(screen.getByRole('button', { name: "Use the page's own icon" }));
		expect(screen.getByTestId('icon-summary-text').textContent?.trim()).toBe("The page's own icon");
		expect(screen.getByTestId('icon-summary-image').getAttribute('src')).toBe(held.address);
	});

	it("Edit icon saved with nothing picked keeps the page's own icon, held or not", async () => {
		for (const page of [held, notHeld]) {
			const { unmount } = render(TileIconField, { props: props('page', page) });
			await fireEvent.click(screen.getByRole('button', { name: /Edit icon|Choose an icon/ }));
			const dlg = await screen.findByRole('dialog', { name: 'Edit icon' });
			await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
			await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
			expect(screen.getByTestId('icon-summary-text').textContent?.trim()).toBe("The page's own icon");
			unmount();
		}
	});

	// Fix round b17 (a): a row's icon cleared by hand in Edit icon is what an empty icon is for a row, HOPS's own icon
	// for it, so the field draws and names what Add gives, never "Default icon" while the tile would get another.
	it("an icon cleared by hand in Edit icon is the row's own icon from HOPS, shown as such", async () => {
		for (const [emptyPointer, words] of [['mdi:server', 'Built-in icon: server'], ['page', "The page's own icon"], ['', 'Default icon']] as const) {
			const { unmount } = render(TileIconField, { props: { ...props('mdi:home', held), emptyPointer } });
			const dlg = await typeIn('');
			await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
			await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
			expect(screen.getByTestId('icon-summary-text').textContent?.trim()).toBe(words);
			unmount();
		}
	});

	// Owner ruling N5 (2026-12-12): Use the page's own icon is a shortcut of the same kind as No icon, so it sits in the
	// icon row beside No icon with exactly No icon's look (one shared shortcut button), never a second look under it.
	it("Use the page's own icon sits in the icon row beside No icon, with No icon's look", () => {
		render(TileIconField, { props: props('mdi:server', held) });
		const pageBtn = screen.getByRole('button', { name: "Use the page's own icon" });
		const noIcon = screen.getByRole('button', { name: 'No icon' });
		expect(pageBtn.parentElement).toBe(noIcon.parentElement);
		expect(pageBtn.parentElement?.classList.contains('icon-shortcuts')).toBe(true);
		expect(pageBtn.parentElement?.parentElement?.classList.contains('icon-row')).toBe(true);
		expect(pageBtn.previousElementSibling).toBe(noIcon);
		expect(pageBtn.className).toBe(noIcon.className);
		expect(pageBtn.classList.contains('icon-shortcut')).toBe(true);
		expect(pageBtn.classList.contains('page-icon-btn')).toBe(false);
	});

	it("a page icon HOPS no longer holds can still be chosen again (Add fetches it again), from the icon row", async () => {
		render(TileIconField, { props: props('mdi:server', notHeld) });
		const pageBtn = screen.getByRole('button', { name: "Use the page's own icon" });
		expect(pageBtn.closest('.icon-row')).toBeTruthy();
		await fireEvent.click(pageBtn);
		expect(screen.getByTestId('icon-summary-text').textContent?.trim()).toBe("The page's own icon");
		expect(screen.getByTestId('page-icon-note').textContent).toBe('Not held.');
	});

	it('a field with no page icon offers none, and "page" means nothing special there', () => {
		render(TileIconField, { props: { pointer: 'mdi:server', pointerFor: 'this tile' } });
		expect(screen.queryByRole('button', { name: "Use the page's own icon" })).toBeNull();
	});
});
