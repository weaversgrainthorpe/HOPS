// The one list's uploads in a picker (R3.4 review B2, B4) and a reveal a newer read replaced (B16). The fake server
// holds `rows`; it answers `at` (the page that holds an entry) as store.ListIcons does. Made-up names only.
import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { narrowRows, pictureList, pictureRow, pictureUsage } from '../../../test/pictureListFixture';

const server = vi.hoisted(() => ({ rows: [] as import('#lib/generated/wire.ts').PictureRow[], atFails: false }));
const api = vi.hoisted(() => ({ getPictureList: vi.fn(), getPictureUsage: vi.fn(), uploadPicture: vi.fn(), previewBackgroundFromAddress: vi.fn(), addPictureFromAddress: vi.fn() }));
vi.mock('#lib/utils/api.ts', async () => ({ ...(await vi.importActual<object>('#lib/utils/api.ts')), ...api }));
const toastMock = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn(), warning: vi.fn(), info: vi.fn() }));
vi.mock('#lib/stores/toast.ts', () => ({ toast: toastMock }));

import PictureList from './PictureList.svelte';

const sky = pictureRow('yours:1', 'Sky');
function answer(ask: { at?: string; size?: number; q?: string; source?: string; category?: string } = {}) {
	const rows = narrowRows(server.rows, ask);
	if (!ask.at) return pictureList(rows.slice(0, ask.size ?? 50));
	const i = rows.findIndex((r) => r.entry.ref === ask.at);
	if (server.atFails || i < 0) return pictureList(rows.slice(0, ask.size ?? 50), { at: { ref: ask.at, found: false } });
	const size = ask.size ?? 50;
	const page = Math.floor(i / size) + 1;
	return pictureList(rows.slice((page - 1) * size, page * size), { page, at: { ref: ask.at, found: true } });
}

beforeEach(() => {
	for (const f of [...Object.values(api), ...Object.values(toastMock)]) f.mockReset();
	server.rows = [structuredClone(sky)];
	server.atFails = false;
	api.getPictureList.mockImplementation(async (_k: string, ask = {}) => answer(ask));
	api.getPictureUsage.mockResolvedValue(pictureUsage());
});

async function upload(label: RegExp, file = new File([new Uint8Array([137, 80, 78, 71])], 'up.png', { type: 'image/png' })) {
	const input = screen.getByLabelText(label) as HTMLInputElement;
	Object.defineProperty(input, 'files', { value: [file], configurable: true });
	await fireEvent.change(input);
}

describe('PictureList: an upload in a slideshow picker joins the slideshow (B2)', () => {
	it('a new background past the first 200 of yours is found through the server, and joins', async () => {
		// 250 of yours that sort before the new one: the first 200 by name don't hold it.
		server.rows = Array.from({ length: 250 }, (_, i) => pictureRow(`yours:${100 + i}`, `A${String(i).padStart(3, '0')}`));
		const up = pictureRow('yours:9', 'Zebra');
		api.uploadPicture.mockImplementation(async () => {
			server.rows = [...server.rows, structuredClone(up)];
			return { entry: up.entry, reused: false };
		});
		const onchoose = vi.fn();
		render(PictureList, { props: { kind: 'background', mode: 'choose', multiple: true, chosen: [], onchoose } });
		await screen.findByRole('list', { name: 'Backgrounds' });
		await upload(/upload/i);
		await waitFor(() => expect(onchoose).toHaveBeenCalledWith(expect.objectContaining({ entry: up.entry })));
	});
	it("one HOPS can't find to add is said beside the upload's result, never dropped quietly", async () => {
		const up = pictureRow('yours:9', 'Zebra');
		api.uploadPicture.mockResolvedValue({ entry: up.entry, reused: false }); // the server never lists it
		server.atFails = true;
		const onchoose = vi.fn();
		render(PictureList, { props: { kind: 'background', mode: 'choose', multiple: true, chosen: [], onchoose } });
		await screen.findByRole('list', { name: 'Backgrounds' });
		await upload(/upload/i);
		await waitFor(() => expect(document.body.textContent).toContain(`Couldn't add "Zebra" to the slideshow`));
		expect(onchoose).not.toHaveBeenCalled();
	});
});

describe('PictureList: an upload in the icon picker that used one already there says which (B4)', () => {
	it('the picker chooses it and a toast names the one HOPS used', async () => {
		const notice = 'This picture is already one of your icons, "Sky"; HOPS used that one';
		api.uploadPicture.mockResolvedValue({ entry: sky.entry, reused: true, notice });
		const onchoose = vi.fn();
		render(PictureList, { props: { kind: 'icon', mode: 'choose', onchoose } });
		await screen.findByRole('list', { name: 'Icons' });
		await upload(/upload/i);
		await waitFor(() => expect(onchoose).toHaveBeenCalled());
		expect(toastMock.success).toHaveBeenCalledWith(notice);
	});
});

describe('PictureList: an upload on Settings › Icons that used one already there says which, where it is seen', () => {
	it('a toast names the one HOPS used (the results card may scroll out of view as the row is shown)', async () => {
		const notice = 'This picture is already one of your icons, "Sky"; HOPS used that one';
		api.uploadPicture.mockResolvedValue({ entry: sky.entry, reused: true, notice });
		render(PictureList, { props: { kind: 'icon', mode: 'manage' } });
		await screen.findByRole('list', { name: 'Icons' });
		await upload(/upload/i);
		await waitFor(() => expect(toastMock.success).toHaveBeenCalledWith(notice));
		expect(document.body.textContent).toContain(notice); // and in the upload's results card, as before
	});
	it('a new upload (nothing reused) adds no toast: the card and the marked row say it', async () => {
		const up = pictureRow('yours:9', 'Zebra');
		api.uploadPicture.mockImplementation(async () => {
			server.rows = [...server.rows, structuredClone(up)];
			return { entry: up.entry, reused: false };
		});
		render(PictureList, { props: { kind: 'icon', mode: 'manage' } });
		await screen.findByRole('list', { name: 'Icons' });
		await upload(/upload/i);
		await waitFor(() => expect(document.body.textContent).toContain('Added as "Zebra"'));
		expect(toastMock.success).not.toHaveBeenCalled();
	});
});

describe('PictureList: a reveal a newer read replaced is asked again, never dropped quietly (B16)', () => {
	it('typing in Search while the new row is being found: the reveal asks again', async () => {
		const up = pictureRow('yours:9', 'Zebra');
		api.uploadPicture.mockImplementation(async () => {
			server.rows = [...server.rows, structuredClone(up)];
			return { entry: up.entry, reused: false };
		});
		let release: () => void = () => {};
		let held = false;
		api.getPictureList.mockImplementation(async (_k: string, ask: { at?: string } = {}) => {
			if (ask.at && !held) {
				held = true; // the reveal's first read waits until a newer read has started
				await new Promise<void>((r) => (release = r));
			}
			return answer(ask);
		});
		render(PictureList, { props: { kind: 'icon', mode: 'manage' } });
		await screen.findByRole('list', { name: 'Icons' });
		server.rows = [...server.rows, ...Array.from({ length: 60 }, (_, i) => pictureRow(`yours:${200 + i}`, `A${i}`))]; // the new one is on page 2
		await upload(/upload/i);
		await waitFor(() => expect(held).toBe(true));
		await fireEvent.input(screen.getByRole('searchbox', { name: 'Search' }), { target: { value: 'z' } });
		await waitFor(() => expect(api.getPictureList.mock.calls.filter((c) => !c[1]?.at).length).toBeGreaterThan(2));
		release();
		await waitFor(() => expect(api.getPictureList.mock.calls.filter((c) => c[1]?.at === 'yours:9').length).toBe(2));
	});
});

// The dialog that holds the list can close, or another row be chosen, while a picture is still on its way (Task 9.36).
describe('PictureList: an upload that ends after the list has gone is still said', () => {
	const png = (name: string) => new File([new Uint8Array([137, 80, 78, 71])], name, { type: 'image/png' });
	async function pick(files: File[]) {
		const input = screen.getByLabelText(/upload/i) as HTMLInputElement;
		Object.defineProperty(input, 'files', { value: files, configurable: true });
		await fireEvent.change(input);
	}
	/** Each upload waits until the test ends it: `end[i]()` adds it, `end[i]('why')` fails it. */
	function heldUploads() {
		const end: ((why?: string) => void)[] = [];
		api.uploadPicture.mockImplementation((_k: string, file: File) => new Promise((ok, no) => {
			const row = pictureRow(`yours:${50 + end.length}`, file.name.replace('.png', ''));
			end.push((why) => {
				if (why) return no(new Error(why));
				server.rows = [...server.rows, structuredClone(row)];
				ok({ entry: row.entry, reused: false });
			});
		}));
		return end;
	}

	it('2 files that both fail: an error that stays names each file and why', async () => {
		const end = heldUploads();
		const list = render(PictureList, { props: { kind: 'background', mode: 'choose', onchoose: vi.fn() } });
		await screen.findByRole('list', { name: 'Backgrounds' });
		await pick([png('beach.png'), png('hill.png')]);
		list.unmount();
		end[0]('The picture is too large.');
		await waitFor(() => expect(end).toHaveLength(2));
		end[1]('The disk is full.');
		await waitFor(() => expect(toastMock.error).toHaveBeenCalledTimes(1));
		expect(toastMock.error).toHaveBeenCalledWith(
			`Couldn't upload any of the 2 files. "beach.png": not uploaded: The picture is too large. "hill.png": not uploaded: The disk is full.`, 0);
	});
	it('files that fail for the same reason share it', async () => {
		const end = heldUploads();
		const list = render(PictureList, { props: { kind: 'background', mode: 'manage' } });
		await screen.findByRole('list', { name: 'Backgrounds' });
		await pick([png('beach.png'), png('hill.png'), png('lake.png')]);
		list.unmount();
		end[0]();
		await waitFor(() => expect(end).toHaveLength(2));
		end[1]('The disk is full.');
		await waitFor(() => expect(end).toHaveLength(3));
		end[2]('The disk is full.');
		await waitFor(() => expect(toastMock.error).toHaveBeenCalledWith(
			`Uploaded 1 background; couldn't upload 2. "hill.png", "lake.png": not uploaded: The disk is full.`, 0));
	});
	it('2 files that both arrive: said, and nothing is chosen', async () => {
		const end = heldUploads();
		const onchoose = vi.fn();
		const list = render(PictureList, { props: { kind: 'background', mode: 'choose', onchoose } });
		await screen.findByRole('list', { name: 'Backgrounds' });
		await pick([png('beach.png'), png('hill.png')]);
		list.unmount();
		end[0]();
		await waitFor(() => expect(end).toHaveLength(2));
		end[1]();
		await waitFor(() => expect(toastMock.success).toHaveBeenCalledWith('Uploaded 2 backgrounds.'));
		expect(onchoose).not.toHaveBeenCalled();
	});
	it('one file, and Choose on another row closes the picker: its failure is said', async () => {
		const end = heldUploads();
		let close: () => void = () => {};
		({ unmount: close } = render(PictureList, { props: { kind: 'icon', mode: 'choose', onchoose: () => close() } }));
		await screen.findByRole('list', { name: 'Icons' });
		await pick([png('router.png')]);
		await fireEvent.click(screen.getByRole('button', { name: 'Choose Sky' }));
		end[0]('The disk is full.');
		await waitFor(() => expect(toastMock.error).toHaveBeenCalledWith(`Couldn't upload "router.png": The disk is full.`, 0));
	});
});

describe('PictureList: a late answer never replaces a later choice', () => {
	it('an upload that ends after Choose on another row, the list still open', async () => {
		let end: () => void = () => {};
		const up = pictureRow('yours:9', 'Zebra');
		api.uploadPicture.mockImplementation(() => new Promise((ok) => (end = () => {
			server.rows = [...server.rows, structuredClone(up)];
			ok({ entry: up.entry, reused: false });
		})));
		const onchoose = vi.fn();
		render(PictureList, { props: { kind: 'background', mode: 'choose', onchoose } });
		await screen.findByRole('list', { name: 'Backgrounds' });
		await upload(/upload/i);
		await fireEvent.click(screen.getByRole('button', { name: 'Choose Sky' }));
		end();
		await waitFor(() => expect(document.body.textContent).toContain('Uploaded 1 background.'));
		await screen.findByRole('button', { name: 'Choose Zebra' });
		await new Promise((r) => setTimeout(r));
		expect(onchoose.mock.calls.map((c) => c[0].name)).toEqual(['Sky']);
	});

	/** "Add and use" pressed and on its way; `first`: done in the open list before it. */
	async function addFromAddress(onchoose: (row: { name: string }) => void, first?: () => Promise<void>) {
		let end: (why?: string) => void = () => {};
		const up = pictureRow('yours:9', 'Zebra');
		api.previewBackgroundFromAddress.mockResolvedValue({ dataUrl: 'data:image/png;base64,iVBORw0KGgo=' });
		api.addPictureFromAddress.mockImplementation(() => new Promise((ok, no) => (end = (why) => {
			if (why) return no(new Error(why));
			server.rows = [...server.rows, structuredClone(up)];
			ok({ entry: up.entry, reused: false });
		})));
		const list = render(PictureList, { props: { kind: 'background', mode: 'choose', onchoose } });
		await screen.findByRole('list', { name: 'Backgrounds' });
		await first?.();
		await fireEvent.click(screen.getByRole('button', { name: 'From address' }));
		await fireEvent.input(screen.getByLabelText("Background's web address"), { target: { value: 'https://example.com/zebra.png' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Preview' }));
		await fireEvent.click(await screen.findByRole('button', { name: 'Add and use' }));
		await waitFor(() => expect(api.addPictureFromAddress).toHaveBeenCalled());
		return { list, end: (why?: string) => end(why) };
	}
	it('From address, added after Choose on another row', async () => {
		const onchoose = vi.fn();
		const { end } = await addFromAddress(onchoose);
		await fireEvent.click(screen.getByRole('button', { name: 'Choose Sky' }));
		end();
		await screen.findByRole('button', { name: 'Choose Zebra' });
		await new Promise((r) => setTimeout(r));
		expect(onchoose.mock.calls.map((c) => c[0].name)).toEqual(['Sky']);
	});
	it('From address with no later choice is still used', async () => {
		const onchoose = vi.fn();
		const { end } = await addFromAddress(onchoose);
		end();
		await waitFor(() => expect(onchoose.mock.calls.map((c) => c[0].name)).toEqual(['Zebra']));
	});
	it('an upload that ends after "Add and use", started later, was used', async () => {
		let endUpload: () => void = () => {};
		const beach = pictureRow('yours:8', 'Beach');
		api.uploadPicture.mockImplementation(() => new Promise((ok) => (endUpload = () => {
			server.rows = [...server.rows, structuredClone(beach)];
			ok({ entry: beach.entry, reused: false });
		})));
		const onchoose = vi.fn();
		const { end } = await addFromAddress(onchoose, () => upload(/to upload/i));
		end();
		await waitFor(() => expect(onchoose).toHaveBeenCalledTimes(1));
		endUpload();
		await waitFor(() => expect(document.body.textContent).toContain('Uploaded 1 background.'));
		await screen.findByRole('button', { name: 'Choose Beach' });
		await new Promise((r) => setTimeout(r));
		expect(onchoose.mock.calls.map((c) => c[0].name)).toEqual(['Zebra']);
	});
	it('an upload that ends before "Add and use", started later, is used until that one is', async () => {
		const beach = pictureRow('yours:8', 'Beach');
		let endUpload: () => void = () => {};
		api.uploadPicture.mockImplementation(() => new Promise((ok) => (endUpload = () => {
			server.rows = [...server.rows, structuredClone(beach)];
			ok({ entry: beach.entry, reused: false });
		})));
		const onchoose = vi.fn();
		const { end } = await addFromAddress(onchoose, () => upload(/to upload/i));
		endUpload();
		await waitFor(() => expect(onchoose).toHaveBeenCalledTimes(1));
		end();
		await waitFor(() => expect(onchoose.mock.calls.map((c) => c[0].name)).toEqual(['Beach', 'Zebra']));
	});
	it('From address added after the list has gone: said once, with no error after it', async () => {
		const { list, end } = await addFromAddress(vi.fn());
		list.unmount();
		api.getPictureList.mockRejectedValue(new Error('HOPS is not answering.'));
		end();
		await waitFor(() => expect(toastMock.success).toHaveBeenCalledTimes(1));
		await new Promise((r) => setTimeout(r));
		expect(toastMock.error).not.toHaveBeenCalled();
	});
	it('From address that fails after the list has gone is said', async () => {
		const { list, end } = await addFromAddress(vi.fn());
		list.unmount();
		end('The disk is full.');
		await waitFor(() => expect(toastMock.error).toHaveBeenCalledWith(`Couldn't add the background: The disk is full.`, 0));
	});
});
