// The one list's uploads in a picker (R3.4 review B2, B4) and a reveal a newer read replaced (B16). The fake server
// holds `rows`; it answers `at` (the page that holds an entry) as store.ListIcons does. Made-up names only.
import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import type { PictureRow } from '$lib/generated/wire';
import { narrowRows, pictureList, pictureRow, pictureUsage } from '../../../test/pictureListFixture';

const server = vi.hoisted(() => ({ rows: [] as import('$lib/generated/wire').PictureRow[], atFails: false }));
const api = vi.hoisted(() => ({ getPictureList: vi.fn(), getPictureUsage: vi.fn(), uploadPicture: vi.fn() }));
vi.mock('$lib/utils/api', async () => ({ ...(await vi.importActual<object>('$lib/utils/api')), ...api }));
const toastMock = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn(), warning: vi.fn(), info: vi.fn() }));
vi.mock('$lib/stores/toast', () => ({ toast: toastMock }));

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
		const notice = 'This picture is already in Settings › Icons as "Sky"; HOPS used that one';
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
		const notice = 'This picture is already in Settings › Icons as "Sky"; HOPS used that one';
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
