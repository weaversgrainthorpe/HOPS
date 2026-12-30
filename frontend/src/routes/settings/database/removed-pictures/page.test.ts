import { describe, it, expect, vi, beforeEach } from 'vitest';

vi.mock('#lib/utils/api.ts', async (orig) => ({
	...(await orig<typeof import('#lib/utils/api.ts')>()),
	getRemovedPictures: vi.fn(),
	deleteRemovedPictures: vi.fn()
}));
vi.mock('#lib/stores/confirmModal.ts', async (orig) => ({ ...(await orig<object>()), confirm: vi.fn(async () => true) }));
vi.mock('#lib/utils/download.ts', async (orig) => ({ ...(await orig<object>()), downloadBlob: vi.fn() }));
vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}) }));
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import Page from './+page.svelte';
import { getRemovedPictures, deleteRemovedPictures, type RemovedRecord } from '#lib/utils/api.ts';
import { confirm } from '#lib/stores/confirmModal.ts';
import { downloadBlob } from '#lib/utils/download.ts';

// Task 195: Settings › Database › Removed pictures. Each pass's list: when and what brought it, each
// picture with why and where it was used; Delete (the shared question); Download text and CSV; a list
// that can't be read is said with Retry, never as empty.
const rec: RemovedRecord = {
	id: 7,
	at: '2026-11-27T14:02:00Z',
	event: 'upgrade',
	copiedIcons: 1,
	copiedBackgrounds: 0,
	removed: 1,
	rows: [
		{
			address: 'https://192.0.2.10/logo.png',
			why: "The site said this picture isn't there",
			reason: 'missing',
			picture: 'icon',
			uses: [{ dashboard: 'Home', place: 'the dashboard', now: { kind: 'dashboard', id: 'd1', name: 'Home', dashboardId: 'd1', dashboardPath: '/home', dashboard: 'Home' } }]
		}
	]
};

describe('Removed pictures', () => {
	beforeEach(() => {
		vi.mocked(getRemovedPictures).mockReset();
		vi.mocked(deleteRemovedPictures).mockReset();
		vi.mocked(downloadBlob).mockReset();
	});

	// Task 8.62: when HOPS tries again (backend/internal/store/outside_once.go: twice at most, the second only at the next
	// start after an upgrade that didn't finish; a restore that failed is put aside, and isn't tried again).
	it('says when HOPS tries a second time, and that it never tries again after that', async () => {
		vi.mocked(getRemovedPictures).mockResolvedValue({ records: [], fetchedAt: '2026-11-27T15:00:00Z' });
		const { container } = render(Page);
		const lede = container.querySelector('.lede')!.textContent!.replace(/\s+/g, ' ').trim();
		expect(lede).toContain(
			'HOPS tries once to copy each icon or background at a web address on another site into HOPS. Only if an update ' +
				"didn't finish does it try once more, at the next start. After that it never tries again by itself. The ones it couldn't copy were removed"
		);
	});

	// Task 9.39 (A39-2): the list also holds picture files of the admin's own, which no other site had.
	it("says that the admin's own pictures are listed too, when their file was gone or couldn't be used", async () => {
		vi.mocked(getRemovedPictures).mockResolvedValue({ records: [], fetchedAt: '2026-11-27T15:00:00Z' });
		const { container } = render(Page);
		const lede = container.querySelector('.lede')!.textContent!.replace(/\s+/g, ' ').trim();
		expect(lede).toContain("and so was any picture of yours whose file was missing or couldn't be used. All of them are listed here");
		expect((await screen.findByText(/No removed pictures yet\./)).textContent!.replace(/\s+/g, ' ').trim()).toBe(
			"No removed pictures yet. A picture HOPS couldn't keep, when older data arrived, is listed here."
		);
	});

	it('lists each pass with each picture, why and where; downloads text and CSV', async () => {
		vi.mocked(getRemovedPictures).mockResolvedValue({ records: [rec], fetchedAt: '2026-11-27T15:00:00Z' });
		render(Page);
		const list = await screen.findByTestId('removed-pictures');
		expect(list.querySelector('h3')?.textContent).toMatch(/^When HOPS was updated, .*2026/);
		expect(list.textContent).toContain('Copied 1 picture into HOPS, to Uploads in Settings › Icons. Removed 1 picture.');
		expect(list.textContent).toContain('https://192.0.2.10/logo.png');
		expect(list.textContent).toContain("Icon removed: The site said this picture isn't there. What used it was left with no icon.");
		expect(screen.getByRole('button', { name: 'Locate Home' })).toBeTruthy();
		await fireEvent.click(screen.getByRole('button', { name: 'Download text' }));
		await fireEvent.click(screen.getByRole('button', { name: 'Download CSV' }));
		const calls = vi.mocked(downloadBlob).mock.calls;
		expect(calls.map((c) => c[1])).toEqual([expect.stringMatching(/^hops-removed-pictures-\d{4}-\d{2}-\d{2}\.txt$/), expect.stringMatching(/^hops-removed-pictures-\d{4}-\d{2}-\d{2}\.csv$/)]);
		expect(await (calls[1][0] as Blob).text()).toContain('2026-11-27T14:02:00.000+00:00,When HOPS was updated,Icon,https://192.0.2.10/logo.png');
	});

	// Owner, 2026-12-10: on the new tables' lists, a place still there has Locate (and Edit… on a
	// tile) by today's name; one deleted since is named as it was then, with no buttons.
	it("the new tables' lists: Locate and Edit… for a tile still there, none for one deleted since", async () => {
		const tables: RemovedRecord = {
			...rec,
			rows: [
				{
					address: 'https://192.0.2.10/logo.png',
					why: "The site said this picture isn't there",
					reason: 'missing',
					picture: 'icon',
					uses: [
						{ dashboard: 'Home', place: 'tab "Main" › tile "Plex"', now: { kind: 'tile', id: 'e1', name: 'Jellyfin', dashboardId: 'd1', dashboardPath: '/home', dashboard: 'Home', tabId: 't1', tab: 'Main' } },
						{ dashboard: 'Home', place: 'tab "Main" › tile "Sonarr"' }
					]
				}
			]
		};
		vi.mocked(getRemovedPictures).mockResolvedValue({ records: [tables], fetchedAt: 'x' });
		render(Page);
		const list = await screen.findByTestId('removed-pictures');
		expect(screen.getByRole('button', { name: 'Locate Jellyfin' })).toBeTruthy();
		expect(screen.getByRole('button', { name: 'Edit Jellyfin' })).toBeTruthy();
		expect(list.textContent).toContain('On the dashboard "Home", named as it was then');
		expect(screen.queryByRole('button', { name: /Sonarr/ })).toBeNull();
	});

	it('Delete asks the shared question, deletes and reads the list again', async () => {
		vi.mocked(getRemovedPictures).mockResolvedValueOnce({ records: [rec], fetchedAt: 'x' }).mockResolvedValueOnce({ records: [], fetchedAt: 'y' });
		vi.mocked(deleteRemovedPictures).mockResolvedValue();
		render(Page);
		await fireEvent.click(await screen.findByRole('button', { name: /^Delete the list from / }));
		expect(vi.mocked(confirm).mock.calls[0][0]).toMatchObject({ title: expect.stringMatching(/^Delete the list from .*2026.*\?$/), confirmText: 'Delete' });
		expect(vi.mocked(confirm).mock.calls[0][0].message).toContain("This can't be undone.");
		await waitFor(() => expect(deleteRemovedPictures).toHaveBeenCalledWith(7));
		expect(await screen.findByText(/No removed pictures yet\./)).toBeTruthy();
	});

	// Review F8: a damaged list is said as damaged, with its time through the formatter and Delete; the
	// others are listed as usual; the downloads say it is damaged.
	it('a damaged list is said, can be deleted, and hides nothing else', async () => {
		const damaged: RemovedRecord = { id: 9, at: '2026-11-26T10:00:00Z', event: 'restore', copiedIcons: 0, copiedBackgrounds: 0, removed: 3, rows: [], damaged: true };
		vi.mocked(getRemovedPictures).mockResolvedValue({ records: [damaged, rec], fetchedAt: 'x' });
		render(Page);
		const bad = await screen.findByText(/This list is damaged/);
		expect(bad.closest('section')?.querySelector('h3')?.textContent).toMatch(/^When a backup was restored, .*2026/);
		expect(bad.closest('section')?.textContent).not.toContain('2026-11-26T10:00:00Z');
		expect(screen.getAllByRole('button', { name: /^Delete the list from / })).toHaveLength(2);
		expect(screen.getByText('https://192.0.2.10/logo.png')).toBeTruthy();
		await fireEvent.click(screen.getByRole('button', { name: 'Download text' }));
		expect(await (vi.mocked(downloadBlob).mock.calls[0][0] as Blob).text()).toContain('This list is damaged');
	});

	it("a list that can't be read is said with Retry, never as empty", async () => {
		vi.mocked(getRemovedPictures).mockRejectedValueOnce(new Error('HOPS is not answering')).mockResolvedValueOnce({ records: [rec], fetchedAt: 'x' });
		render(Page);
		expect((await screen.findByRole('alert')).textContent).toContain("Couldn't load the list of removed pictures: HOPS is not answering");
		expect(screen.queryByText(/No removed pictures yet/)).toBeNull();
		await fireEvent.click(screen.getByRole('button', { name: /Retry/ }));
		expect(await screen.findByTestId('removed-pictures')).toBeTruthy();
	});
});
