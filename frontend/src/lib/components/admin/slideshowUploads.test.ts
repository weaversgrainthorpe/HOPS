// A picture still uploading belongs to the slideshow it was uploaded into: Save waits for it, as Edit icon's Save waits
// for its upload, so a slideshow is never saved without it and with no word (R36-1).
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { narrowRows, pictureList, pictureRow, pictureUsage } from '../../../test/pictureListFixture';

const server = vi.hoisted(() => ({ rows: [] as import('#lib/generated/wire.ts').PictureRow[] }));
const api = vi.hoisted(() => ({ getPictureList: vi.fn(), getPictureUsage: vi.fn(), uploadPicture: vi.fn() }));
vi.mock('#lib/utils/api.ts', async () => ({ ...(await vi.importActual<object>('#lib/utils/api.ts')), ...api }));

import BackgroundConfigModal from './BackgroundConfigModal.svelte';
import DashboardEditModal from '../editor/DashboardEditModal.svelte';
import { draft, home, resetEditor, setLayout, startSession } from '#lib/components/editor/editorTestKit.ts';
import type { Background } from '#lib/types/index.ts';

const sky = pictureRow('yours:1', 'Sky');
const slideshow: Background = { kind: 'slideshow', images: ['yours:1'], interval: 30 };
/** Ends each upload as it is reached: end[0]() the first; end[0]('why') fails it. */
let end: ((why?: string) => void)[] = [];

beforeEach(() => {
	for (const f of Object.values(api)) f.mockReset();
	server.rows = [structuredClone(sky)];
	end = [];
	api.getPictureUsage.mockResolvedValue(pictureUsage());
	api.getPictureList.mockImplementation(async (_k: string, ask: { at?: string; size?: number; q?: string } = {}) => {
		const rows = narrowRows(server.rows, ask);
		if (!ask.at) return pictureList(rows);
		const row = rows.find((r) => r.entry.ref === ask.at);
		return pictureList(row ? [row] : [], { at: { ref: ask.at, found: !!row } });
	});
	api.uploadPicture.mockImplementation((_k: string, file: File) => new Promise((ok, no) => {
		const row = pictureRow(`yours:${50 + end.length}`, file.name.replace('.png', ''));
		end.push((why) => {
			if (why) return no(new Error(why));
			server.rows = [...server.rows, structuredClone(row)];
			ok({ entry: row.entry, reused: false });
		});
	}));
	resetEditor();
	setLayout([{ ...home(), backgrounds: [sky.entry] }]);
});
afterEach(() => resetEditor());

const save = () => screen.getByRole('button', { name: /^(Save|Saving…)$/ }) as HTMLButtonElement;
async function pick(...names: string[]) {
	await screen.findByRole('list', { name: 'Backgrounds' });
	const input = screen.getByLabelText(/to upload/i) as HTMLInputElement;
	Object.defineProperty(input, 'files', { value: names.map((n) => new File([new Uint8Array([137, 80, 78, 71])], n, { type: 'image/png' })), configurable: true });
	await fireEvent.change(input);
}
/** Save, and Ctrl+Enter, while a picture is on its way: the button shows it is working and nothing is saved. */
async function saveWaits() {
	expect(save().disabled).toBe(true);
	expect(save().getAttribute('aria-busy')).toBe('true');
	await fireEvent.keyDown(screen.getByRole('list', { name: 'Backgrounds' }), { key: 'Enter', ctrlKey: true });
}

describe('Save while pictures upload into a slideshow', () => {
	it('a tab or folder: it waits until all have ended, then saves the slideshow with them', async () => {
		const onSave = vi.fn();
		render(BackgroundConfigModal, { props: { level: 'tab', runtime: { reducedMotion: false }, background: slideshow, onSave, onCancel: vi.fn() } });
		await pick('beach.png', 'hill.png');
		await saveWaits();
		end[0]();
		await waitFor(() => expect(end).toHaveLength(2));
		await saveWaits();
		expect(onSave).not.toHaveBeenCalled();
		end[1]();
		await waitFor(() => expect(save().disabled).toBe(false));
		await fireEvent.click(save());
		expect(onSave.mock.calls[0][0].images).toEqual(['yours:1', 'yours:50', 'yours:51']);
	});

	it('one that fails is said beside the list, and Save can be used again', async () => {
		const onSave = vi.fn();
		render(BackgroundConfigModal, { props: { level: 'tab', runtime: { reducedMotion: false }, background: slideshow, onSave, onCancel: vi.fn() } });
		await pick('beach.png', 'hill.png');
		end[0]('The disk is full.');
		await waitFor(() => expect(end).toHaveLength(2));
		end[1]();
		await waitFor(() => expect(save().disabled).toBe(false));
		expect(document.body.textContent).toContain('The disk is full.');
		await fireEvent.click(save());
		expect(onSave.mock.calls[0][0].images).toEqual(['yours:1', 'yours:51']);
	});

	it('another type chosen meanwhile (the list has gone): Save waits for nothing', async () => {
		const onSave = vi.fn();
		render(BackgroundConfigModal, { props: { level: 'tab', runtime: { reducedMotion: false }, background: slideshow, onSave, onCancel: vi.fn() } });
		await pick('beach.png', 'hill.png');
		await fireEvent.click(screen.getByRole('button', { name: 'Colour' }));
		await waitFor(() => expect(save().disabled).toBe(false));
		await fireEvent.click(save());
		expect(onSave.mock.calls[0][0].kind).toBe('colour');
	});

	it("the dashboard's: Edit dashboard's Save waits too", async () => {
		setLayout([{ ...home(), backgrounds: [sky.entry], background: slideshow }]);
		startSession();
		const onClose = vi.fn();
		render(DashboardEditModal, { props: { dashboardId: 'd1', background: slideshow, initialSection: 'background', onClose } });
		await pick('beach.png', 'hill.png');
		await saveWaits();
		end[0]();
		await waitFor(() => expect(end).toHaveLength(2));
		end[1]();
		expect(onClose).not.toHaveBeenCalled();
		await waitFor(() => expect(save().disabled).toBe(false));
		await fireEvent.click(save());
		await waitFor(() => expect(onClose).toHaveBeenCalled());
		expect(draft().background?.images).toEqual(['yours:1', 'yours:50', 'yours:51']);
	});
});
