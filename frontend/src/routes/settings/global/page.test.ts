import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';

// /settings/global: the global settings, on their own page. The shell only shows a page
// once signed in (with no pending password change), so the page loads its settings when it opens.
vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));
vi.mock('#lib/utils/api.ts', async () => ({
	...(await vi.importActual<object>('#lib/utils/api.ts')),
	listSettings: vi.fn(),
	restartHops: vi.fn(),
	getConfig: vi.fn(() => new Promise(() => {}))
}));
vi.mock('#lib/settings/restartHops.ts', async () => ({
	...(await vi.importActual<object>('#lib/settings/restartHops.ts')),
	waitForRestart: vi.fn(),
	waitForAddress: vi.fn()
}));
// The Time zone map's data: HOPS's real built-in map, unless a test makes it fail.
vi.mock('#lib/settings/zoneMap.ts', async () => {
	const actual = await vi.importActual<typeof import('#lib/settings/zoneMap.ts')>('#lib/settings/zoneMap.ts');
	const { readMapFileFromDisk } = await import('../../../test/zoneMapFiles');
	return {
		...actual,
		loadZoneMap: vi.fn(() => actual.loadZoneMap(readMapFileFromDisk)),
		loadZoneHours: vi.fn(() => actual.loadZoneHours(readMapFileFromDisk))
	};
});
vi.mock('#lib/stores/config.ts', async () => ({
	...(await vi.importActual<object>('#lib/stores/config.ts')),
	saveGlobalSetting: vi.fn(async () => ({ success: true })),
	saveGlobalSettingList: vi.fn(async () => ({ success: true })),
	resetGlobalSetting: vi.fn(async () => ({ success: true }))
}));

import * as api from '#lib/utils/api.ts';
import { resetGlobalSetting, saveGlobalSetting, settingsReturn } from '#lib/stores/config.ts';
import { get } from 'svelte/store';
import { goto } from '$app/navigation';
import { globalNav, jumpToGroup, resetGlobalNavForTests } from '#lib/settings/globalNav.ts';
import { globalAnimations } from '#lib/settings/globalAnimations.ts';
import Page from './+page.svelte';
import { answering } from '../../../test/settingsAnswer';
import { waitForRestart, waitForAddress, forgetPortAtLoad } from '#lib/settings/restartHops.ts';
import { guardNavigation, guardUnload, pageUnsaved, resetEditSessionForTests } from '#lib/stores/editSession.ts';
import { confirmModalState, closeConfirmModal } from '#lib/stores/confirmModal.ts';
import { HopsUnreachableError } from '#lib/utils/errors.ts';
import { loadZoneMap } from '#lib/settings/zoneMap.ts';
import { forgetServerClock, noteServerClock } from '#lib/utils/dateTime.ts';
// The map's own projection (a plain node build script), so a click lands where the map draws a place.
import { HEIGHT, project } from '../../../../scripts/generate-zone-map.mjs';

const listSettings = answering(api.listSettings);
const save = saveGlobalSetting as unknown as ReturnType<typeof vi.fn>;
const resetSetting = resetGlobalSetting as unknown as ReturnType<typeof vi.fn>;
const loadMap = loadZoneMap as unknown as ReturnType<typeof vi.fn>;

const LOG = { key: 'log.level', value: 'info', default: 'info', type: 'log_level', enum: ['debug', 'info'], description: 'Log level', restartRequired: false };
const PORT = { key: 'server.port', value: '8080', default: '8080', type: 'int', min: 1, max: 65535, description: 'Port', restartRequired: true };

beforeEach(() => {
	vi.clearAllMocks();
	resetGlobalNavForTests();
	forgetPortAtLoad(); // each test is a fresh document
	listSettings.mockResolvedValue({ settings: [LOG, PORT] });
});

// jsdom has no canvas: ZoneMap measures its hour words without one (its own fallback), so getContext answers null
// here rather than printing jsdom's "Not implemented" line for every map drawn (branch review W4).
let noCanvas: ReturnType<typeof vi.spyOn>;
beforeEach(() => {
	noCanvas = vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockImplementation(() => null);
});
afterEach(() => noCanvas.mockRestore());

describe('/settings/global: a setting changed in another tab (AU7)', () => {
	it('on a return with nothing typed, the fresh values replace the shown ones', async () => {
		render(Page);
		const log = (await screen.findByLabelText(/How much HOPS writes to its log/)) as HTMLSelectElement;
		expect(log.value).toBe('info');
		listSettings.mockResolvedValue({ settings: [{ ...LOG, value: 'debug' }, PORT] });
		settingsReturn.update((n) => n + 1);
		await waitFor(() => expect((screen.getByLabelText(/How much HOPS writes to its log/) as HTMLSelectElement).value).toBe('debug'));
		expect(screen.queryByTestId('settings-changed-elsewhere')).toBeNull();
	});

	it('with an unsaved edit, the edit is kept and a line says the saved settings changed elsewhere, with Reload settings', async () => {
		render(Page);
		const port = (await screen.findByLabelText(/Port/)) as HTMLInputElement;
		await fireEvent.input(port, { target: { value: '9090' } });
		listSettings.mockResolvedValue({ settings: [{ ...LOG, value: 'debug' }, PORT] });
		settingsReturn.update((n) => n + 1);
		const line = await screen.findByTestId('settings-changed-elsewhere');
		expect(line.textContent).toContain('These settings were changed in another tab. Reload to see them.');
		expect((screen.getByLabelText(/Port/) as HTMLInputElement).value).toBe('9090');
		expect((screen.getByLabelText(/How much HOPS writes to its log/) as HTMLSelectElement).value).toBe('info');
		// Reload asks first, with the question leaving the page asks (Task 9.32, A32-3): Stay keeps what is typed.
		const reload = screen.getByRole('button', { name: 'Reload settings' });
		await fireEvent.click(reload);
		await waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
		expect(get(confirmModalState).options).toMatchObject({ title: 'Unsaved changes', confirmText: 'Save', alternateText: 'Discard', cancelText: 'Stay' });
		closeConfirmModal(false);
		await new Promise((r) => setTimeout(r, 0));
		expect((screen.getByLabelText(/Port/) as HTMLInputElement).value).toBe('9090');
		await fireEvent.click(reload);
		await waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
		closeConfirmModal('alternate'); // Discard
		await waitFor(() => expect((screen.getByLabelText(/How much HOPS writes to its log/) as HTMLSelectElement).value).toBe('debug'));
		expect((screen.getByLabelText(/Port/) as HTMLInputElement).value).toBe('8080');
		expect(save).not.toHaveBeenCalled();
		expect(screen.queryByTestId('settings-changed-elsewhere')).toBeNull();
	});

	it("Reload settings: Save saves what is typed first; one HOPS refuses stays, with why, and nothing is reloaded", async () => {
		render(Page);
		await fireEvent.input(await screen.findByLabelText(/Port/), { target: { value: '9090' } });
		listSettings.mockResolvedValue({ settings: [{ ...LOG, value: 'debug' }, PORT] });
		settingsReturn.update((n) => n + 1);
		await screen.findByTestId('settings-changed-elsewhere');
		save.mockRejectedValueOnce(new Error('Port 9090 is in use'));
		await fireEvent.click(screen.getByRole('button', { name: 'Reload settings' }));
		await waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
		const reads = listSettings.mock.calls.length;
		closeConfirmModal(true);
		expect(await screen.findByText(/Port 9090 is in use/)).toBeTruthy();
		expect((screen.getByLabelText(/Port/) as HTMLInputElement).value).toBe('9090');
		expect(listSettings).toHaveBeenCalledTimes(reads);
	});

	it('with an unsaved edit and nothing changed elsewhere, nothing is said', async () => {
		render(Page);
		const port = (await screen.findByLabelText(/Port/)) as HTMLInputElement;
		await fireEvent.input(port, { target: { value: '9090' } });
		settingsReturn.update((n) => n + 1);
		await waitFor(() => expect(listSettings).toHaveBeenCalledTimes(2));
		expect(screen.queryByTestId('settings-changed-elsewhere')).toBeNull();
		expect((screen.getByLabelText(/Port/) as HTMLInputElement).value).toBe('9090');
	});

	it('a failed re-read keeps the shown values and says they may be out of date', async () => {
		render(Page);
		await screen.findByLabelText(/Port/);
		listSettings.mockRejectedValueOnce(new Error('server unreachable'));
		settingsReturn.update((n) => n + 1);
		expect(await screen.findByText(/Couldn't load the latest settings: server unreachable/)).toBeTruthy();
		expect(screen.getByText('The settings below were loaded earlier and may be out of date.')).toBeTruthy();
		expect(document.querySelector('.groups.stale-data')).toBeTruthy();
	});
});

describe('/settings/global', () => {
	it('loads the settings once and shows them grouped', async () => {
		render(Page);
		expect(screen.getByRole('heading', { name: 'Global settings', level: 2 })).toBeTruthy();
		// Log level and port are both in "Server".
		expect(await screen.findByRole('heading', { name: 'Server', level: 3 })).toBeTruthy();
		expect(screen.getAllByRole('heading', { level: 3 })).toHaveLength(1);
		expect(listSettings).toHaveBeenCalledTimes(1);
		expect((screen.getByLabelText(/How much HOPS writes to its log/) as HTMLSelectElement).value).toBe('info');
	});

	it('every row has the same shape: control, then Reset to default/Discard/Save beside it; boxes fit their values', async () => {
		render(Page);
		const port = (await screen.findByLabelText(/Port/)) as HTMLInputElement;
		for (const el of [port, screen.getByLabelText(/How much HOPS writes to its log/)]) {
			const input = el.closest('.row-input') as HTMLElement;
			// The control and the buttons are the two cells of one line, in this order.
			expect(Array.from(input.children).map((c) => c.className.split(' ')[0])).toEqual(['row-control', 'row-actions']);
			const names = Array.from(input.querySelectorAll('.row-actions button')).map((b) => b.textContent?.trim());
			expect(names.slice(-2)).toEqual(['Discard', 'Save']);
		}
		// A number box is sized to its largest value (65535: five digits), not the column.
		expect(port.style.width).toBe('calc(5ch + 3.5rem)');
		// The label side comes first in the row, so the description keeps the room.
		expect(port.closest('.row')!.firstElementChild!.classList.contains('row-label')).toBe(true);
	});

	it('every row is the shared SettingRow, the same skeleton as Edit dashboard › Settings (Task 94)', async () => {
		render(Page);
		await screen.findByLabelText(/Port/);
		const rows = Array.from(document.querySelectorAll('.setting-rows > *'));
		expect(rows.length).toBeGreaterThan(1);
		for (const r of rows) {
			const row = r.firstElementChild!;
			const [text, input] = Array.from(row.children);
			expect([
				r.hasAttribute('data-setting-row'),
				r.className.split(' ')[0],
				row.className.split(' ')[0],
				text.className.split(' ')[0],
				text.firstElementChild!.className.split(' ')[0],
				input.className.split(' ')[0],
				Array.from(input.children).map((c) => c.className.split(' ')[0])
			]).toEqual([true, 'setting-row', 'row', 'row-label', 'label-text', 'row-input', ['row-control', 'row-actions']]);
		}
	});

	it('Reset to default sits before Discard and Save, each with the shared action icon', async () => {
		render(Page);
		const port = (await screen.findByLabelText(/Port/)) as HTMLInputElement;
		await fireEvent.input(port, { target: { value: '9090' } });
		const names = Array.from(port.closest('.row')!.querySelectorAll('.row-actions button')).map((b) => b.textContent?.trim());
		expect(names).toEqual(['Reset to default', 'Discard', 'Save']);
		const icons = Array.from(port.closest('.row')!.querySelectorAll('.row-actions button')).map((b) => b.getAttribute('data-icon'));
		expect(icons).toEqual(['mdi:restart', 'mdi:close-circle-outline', 'mdi:content-save']);
	});

	it('in a Docker container the port row says to change the port mapping instead', async () => {
		listSettings.mockResolvedValue({ settings: [LOG, PORT], runtime: { container: true, portMapped: true } });
		render(Page);
		const note = await screen.findByTestId('container-port-note');
		expect(note.textContent).toMatch(/change the ports: line in docker-compose\.yml/);
		expect(note.textContent).toContain("in the folder that holds docker-compose.yml, run docker compose up -d");
		// Unavailable there: no Save, and the box is disabled (not only read-only), its name saying why.
		const port = screen.getByLabelText(/Port/) as HTMLInputElement;
		expect(port.disabled).toBe(true);
		expect(port.value).toBe('8080');
		expect(port.closest('.row')!.querySelector('.label-text .unavailable-why')!.textContent?.trim()).toBe('— set by your container');
		expect(port.closest('.row')!.querySelector('.row-actions button')).toBeNull();
	});

	it("in a container on the host's own network the port and Listen on are changed here: there is no port mapping", async () => {
		const LISTEN = { key: 'server.listen', value: 'all', default: 'all', type: 'enum', enum: ['all', 'local'], description: 'Listen', restartRequired: true, inUse: 'all' };
		listSettings.mockResolvedValue({ settings: [LOG, PORT, LISTEN], runtime: { container: true, portMapped: false } });
		render(Page);
		const port = (await screen.findByLabelText(/Port/)) as HTMLInputElement;
		expect(port.disabled).toBe(false);
		expect(screen.queryByTestId('container-port-note')).toBeNull();
		expect(document.body.textContent).not.toMatch(/set by your container/);
	});

	it('outside a container there is no port-mapping note', async () => {
		render(Page);
		await screen.findByLabelText(/Port/);
		expect(screen.queryByTestId('container-port-note')).toBeNull();
	});

	it('a failed load says so (never an empty page as if there were no settings)', async () => {
		listSettings.mockRejectedValueOnce(new Error('server unreachable'));
		render(Page);
		expect(await screen.findByText(/Couldn't load the settings: server unreachable\./)).toBeTruthy();
		expect(screen.queryByRole('heading', { level: 3 })).toBeNull();
	});

	it('Save writes the draft; a restart-required save raises the restart banner', async () => {
		listSettings.mockResolvedValueOnce({ settings: [LOG, { ...PORT, inUse: '8080' }] });
		listSettings.mockResolvedValueOnce({ settings: [LOG, { ...PORT, value: '9090', inUse: '8080', pendingRestart: true }] });
		render(Page);
		const port = (await screen.findByLabelText(/Port/)) as HTMLInputElement;
		await fireEvent.input(port, { target: { value: '9090' } });
		const row = port.closest('.row') as HTMLElement;
		await fireEvent.click(Array.from(row.querySelectorAll('button')).find((b) => b.textContent?.trim() === 'Save')!);
		await waitFor(() => expect(save).toHaveBeenCalled());
		expect(save.mock.calls[0][0]).toBe('server.port');
		expect(String(save.mock.calls[0][1])).toBe('9090');
		// What waits for a restart is the server's to say: read again after the save.
		await waitFor(() => expect(listSettings).toHaveBeenCalledTimes(2));
		expect((await screen.findByTestId('restart-banner')).textContent).toMatch(/Applies after restart:\s*Port HOPS answers on\./);
		// Saved: the row is no longer "unsaved" (a number input's value is stored as its text).
		const saveBtn = Array.from(row.querySelectorAll('button')).find((b) => b.textContent?.trim() === 'Save') as HTMLButtonElement;
		await waitFor(() => expect(saveBtn.disabled).toBe(true));
		expect(row.classList.contains('dirty')).toBe(false);
	});

	it('a cleared number is refused on the row ("Enter a whole number…", with the range) and never sent', async () => {
		render(Page);
		const port = (await screen.findByLabelText(/Port/)) as HTMLInputElement;
		await fireEvent.input(port, { target: { value: '' } });
		const row = port.closest('.row') as HTMLElement;
		await fireEvent.click(Array.from(row.querySelectorAll('button')).find((b) => b.textContent?.trim() === 'Save')!);
		await waitFor(() => expect(row.textContent).toMatch(/Enter a whole number/));
		expect(save).not.toHaveBeenCalled();
	});

	it('a refused save shows the reason on the row', async () => {
		save.mockRejectedValueOnce(new Error('out of range'));
		render(Page);
		const port = (await screen.findByLabelText(/Port/)) as HTMLInputElement;
		await fireEvent.input(port, { target: { value: '9' } });
		const row = port.closest('.row') as HTMLElement;
		await fireEvent.click(Array.from(row.querySelectorAll('button')).find((b) => b.textContent?.trim() === 'Save')!);
		await waitFor(() => expect(row.textContent).toContain('out of range'));
	});
});

describe('/settings/global upload limits', () => {
	const MB = 1048576;
	const IMPORT = { key: 'upload.max_bytes_import', value: String(50 * MB), default: String(50 * MB), type: 'bytes', min: MB, max: 200 * MB, description: 'Imports bigger than this are refused.', restartRequired: false };
	const UNUSABLE_ICON = "The saved value can't be used, so HOPS uses its default until you save this setting again. Use a size from 1 MB to 10 MB.";
	const ICON = { key: 'upload.max_bytes_icon', value: String(2 * MB), default: String(2 * MB), type: 'bytes', min: MB, max: 10 * MB, description: 'Icon uploads bigger than this are refused.', restartRequired: false, chosen: true, unusable: UNUSABLE_ICON };

	beforeEach(() => listSettings.mockResolvedValue({ settings: [IMPORT, ICON] }));

	it('labels each limit plainly and shows it in MB, with no "min"', async () => {
		render(Page);
		const imp = (await screen.findByLabelText(/Largest import file/)) as HTMLInputElement;
		expect(imp.value).toBe('50');
		expect(screen.getByLabelText(/Largest icon/)).toBeTruthy();
		const row = imp.closest('.row') as HTMLElement;
		expect(row.textContent).toContain('MB');
		expect(row.textContent).not.toMatch(/\bmin\b/i);
		expect(row.textContent).not.toContain('52428800');
	});

	it('Save converts MB to bytes', async () => {
		render(Page);
		const imp = (await screen.findByLabelText(/Largest import file/)) as HTMLInputElement;
		await fireEvent.input(imp, { target: { value: '75' } });
		const row = imp.closest('.row') as HTMLElement;
		await fireEvent.click(Array.from(row.querySelectorAll('button')).find((b) => b.textContent?.trim() === 'Save')!);
		await waitFor(() => expect(save).toHaveBeenCalledWith('upload.max_bytes_import', String(75 * MB)));
	});

	for (const bad of ['0.5', '', 'abc']) {
		it(`refuses ${JSON.stringify(bad)} with "Must be at least 1 MB" and does not save`, async () => {
			render(Page);
			const imp = (await screen.findByLabelText(/Largest import file/)) as HTMLInputElement;
			await fireEvent.input(imp, { target: { value: bad } });
			const row = imp.closest('.row') as HTMLElement;
			await fireEvent.click(Array.from(row.querySelectorAll('button')).find((b) => b.textContent?.trim() === 'Save')!);
			await waitFor(() => expect(row.textContent).toContain('Must be at least 1 MB'));
			expect(save).not.toHaveBeenCalled();
		});
	}

	it("a saved value HOPS can't use is said in HOPS's own words, the default is shown, and saving the row again clears it", async () => {
		render(Page);
		// Said at the top (with the row's name) and on the row.
		expect(await screen.findByTestId('unusable-upload.max_bytes_icon')).toHaveTextContent(UNUSABLE_ICON);
		// After the name and a colon, the sentence starts without its capital.
		expect(document.querySelector('.adjusted-banner')!.textContent).toContain(`Largest icon: t${UNUSABLE_ICON.slice(1)}`);
		const icon = screen.getByLabelText(/Largest icon/) as HTMLInputElement;
		expect(icon.value).toBe('2');
		// Saving the setting again is how the admin puts it right, so Save is available.
		const row = icon.closest('.row') as HTMLElement;
		const saveBtn = Array.from(row.querySelectorAll('button')).find((b) => b.textContent?.trim() === 'Save') as HTMLButtonElement;
		expect(saveBtn.disabled).toBe(false);
		await fireEvent.click(saveBtn);
		await waitFor(() => expect(save).toHaveBeenCalledWith('upload.max_bytes_icon', String(2 * MB)));
		await waitFor(() => expect(screen.queryByText(/The saved value can't be used/)).toBeNull());
	});
});

describe('/settings/global Animations', () => {
	const ANIM = {
		key: 'display.animations', value: 'on', default: 'on', type: 'enum', enum: ['off', 'on', 'always'],
		description: 'Animations in the editor.', restartRequired: false
	};
	const NOTE = 'Your device asks for reduced motion — animations are off on this device';
	const realMatchMedia = window.matchMedia;
	function reducedMotion(reduce: boolean) {
		window.matchMedia = ((q: string) => ({
			matches: reduce && /prefers-reduced-motion:\s*reduce/.test(q), media: q, onchange: null,
			addEventListener: () => {}, removeEventListener: () => {}, addListener: () => {}, removeListener: () => {},
			dispatchEvent: () => false
		})) as unknown as typeof window.matchMedia;
	}
	beforeEach(() => listSettings.mockResolvedValue({ settings: [ANIM] }));
	afterEach(() => { window.matchMedia = realMatchMedia; });

	it('shows "Animations" under Look & motion as On / Off / Always, On by default, and saves a choice', async () => {
		reducedMotion(false);
		render(Page);
		expect(await screen.findByRole('heading', { name: 'Look & motion', level: 3 })).toBeTruthy();
		const sel = screen.getByLabelText(/^Animations/) as HTMLSelectElement;
		expect(sel.tagName).toBe('SELECT');
		expect(Array.from(sel.options).map((o) => [o.value, o.textContent?.trim()])).toEqual([
			['off', 'Off'], ['on', 'On'], ['always', 'Always']
		]);
		expect(sel.value).toBe('on');
		expect(screen.queryByText(NOTE)).toBeNull(); // the device does not ask for reduced motion
		await fireEvent.change(sel, { target: { value: 'always' } });
		const row = sel.closest('.row') as HTMLElement;
		await fireEvent.click(Array.from(row.querySelectorAll('button')).find((b) => b.textContent?.trim() === 'Save')!);
		await waitFor(() => expect(save).toHaveBeenCalledWith('display.animations', 'always'));
	});

	it('On while the device asks for reduced motion: a visible note says animations are off here (never silent)', async () => {
		reducedMotion(true);
		render(Page);
		const sel = (await screen.findByLabelText(/^Animations/)) as HTMLSelectElement;
		const note = await screen.findByText(NOTE);
		expect(note.closest('.row')).toBe(sel.closest('.row'));
		// Always plays anyway, and Off plays nothing on any device: no note for either.
		await fireEvent.change(sel, { target: { value: 'always' } });
		await waitFor(() => expect(screen.queryByText(NOTE)).toBeNull());
		await fireEvent.change(sel, { target: { value: 'off' } });
		expect(screen.queryByText(NOTE)).toBeNull();
		await fireEvent.change(sel, { target: { value: 'on' } });
		expect(await screen.findByText(NOTE)).toBeTruthy();
	});
});

// "Keep the tabs and Recently used at the top while scrolling" (Task 64): an On/Off in Look & motion,
// the same control, help and save as every other on/off there.
describe('/settings/global: keep the tabs at the top', () => {
	const HELP = 'On a short screen (a phone, or a short window) only the tabs stay; Recently used scrolls away to leave room for your tiles.';
	const STICKY = { key: 'display.sticky_bars', value: 'true', default: 'true', type: 'bool', description: HELP, restartRequired: false };

	it('shows under Look & motion, On by default with its help, and saves Off', async () => {
		listSettings.mockResolvedValue({ settings: [STICKY] });
		render(Page);
		expect(await screen.findByRole('heading', { name: 'Look & motion', level: 3 })).toBeTruthy();
		const box = screen.getByLabelText(/^Keep the tabs and Recently used at the top while scrolling/) as HTMLInputElement;
		expect(box.type).toBe('checkbox');
		expect(box.checked).toBe(true);
		const row = box.closest('.row') as HTMLElement;
		expect(row.textContent).toContain(HELP);
		// The default is on the top line, in the tag beside the name; a tick box has no range, so no small print.
		expect(row.querySelector('[data-testid="default-display.sticky_bars"]')?.textContent).toBe('Default (On)');
		expect(row.querySelector('.meta')?.childElementCount).toBe(0);
		await fireEvent.click(box);
		// Changed: the tag in the same place still says the default; the small print never does.
		await waitFor(() => expect(row.querySelector('.label-text [data-testid="changed-display.sticky_bars"]')?.textContent).toBe('Changed (default On)'));
		expect(row.querySelector('[data-testid="default-display.sticky_bars"]')).toBeNull();
		expect(row.querySelector('.meta')?.childElementCount).toBe(0);
		expect(row.querySelector('.meta')?.textContent).not.toContain('Default');
		await fireEvent.click(Array.from(row.querySelectorAll('button')).find((b) => b.textContent?.trim() === 'Save')!);
		await waitFor(() => expect(save).toHaveBeenCalledWith('display.sticky_bars', 'false'));
	});
});

// The settings in logical groups (one table), each a section the sidebar jumps to.
describe('/settings/global groups', () => {
	const ANIM = { key: 'display.animations', value: 'off', default: 'on', type: 'enum', enum: ['on', 'off', 'always'], description: 'Animations.', restartRequired: false };
	const IDLE = { key: 'editmode.idle_timeout_minutes', value: '15', default: '15', type: 'duration_minutes', min: 0, max: 1440, description: 'Idle.', restartRequired: false };
	const NEW = { key: 'brand.new_thing', value: '3', default: '3', type: 'int', min: 1, max: 9, description: 'A setting the table does not know yet.', restartRequired: false };

	it('shows the groups in table order as sections with their hash ids; an unknown key is in "Other", last, and editable', async () => {
		listSettings.mockResolvedValue({ settings: [NEW, PORT, IDLE, ANIM, LOG] });
		render(Page);
		await screen.findByRole('heading', { name: 'Other', level: 3 });
		const headings = screen.getAllByRole('heading', { level: 3 });
		expect(headings.map((h) => h.textContent?.trim())).toEqual(['Server', 'Look & motion', 'Editing', 'Other']);
		expect(headings.map((h) => h.closest('section')?.id)).toEqual(['server', 'look-motion', 'editing', 'other']);
		// Within a group, the table's order: port before log level. No key chips (server.port) on the rows.
		const server = headings[0].closest('section')!;
		expect(Array.from(server.querySelectorAll('.row')).map((r) => r.getAttribute('data-setting'))).toEqual(['server.port', 'log.level']);
		expect(document.querySelector('.meta-key')).toBeNull();
		expect(server.textContent).not.toContain('server.port');
		// The unknown setting is never hidden, and saves like any other.
		const other = headings[3].closest('section')!;
		const input = other.querySelector('input') as HTMLInputElement;
		await fireEvent.input(input, { target: { value: '5' } });
		await fireEvent.click(Array.from(other.querySelectorAll('button')).find((b) => b.textContent?.trim() === 'Save')!);
		await waitFor(() => expect(save).toHaveBeenCalled());
		expect(save.mock.calls[0][0]).toBe('brand.new_thing');
		expect(String(save.mock.calls[0][1])).toBe('5');
	});

	it('pages outside a dashboard follow the saved Animations choice (the global setting itself)', async () => {
		globalAnimations.set(null);
		listSettings.mockResolvedValue({ settings: [ANIM, LOG] });
		render(Page);
		await waitFor(() => expect(get(globalAnimations)).toBe('off'));
		globalAnimations.set(null);
	});

	it('tells the sidebar its groups and the saved Animations choice; leaving the page clears them', async () => {
		listSettings.mockResolvedValue({ settings: [PORT, ANIM] });
		const { unmount } = render(Page);
		await screen.findByRole('heading', { name: 'Look & motion', level: 3 });
		await waitFor(() => expect(get(globalNav).groups).toEqual([
			{ id: 'server', label: 'Server' },
			{ id: 'look-motion', label: 'Look & motion' }
		]));
		expect(get(globalNav).active).toBe('server');
		expect(get(globalNav).animations).toBe('off');
		unmount();
		expect(get(globalNav).groups).toEqual([]);
	});

	it('a failed load lists no groups (never a sidebar of groups with nothing behind them)', async () => {
		listSettings.mockRejectedValueOnce(new Error('down'));
		render(Page);
		await screen.findByText(/Couldn't load the settings: down\./);
		expect(get(globalNav).groups).toEqual([]);
	});
});

// Batch A: the global settings join the shared leave guard (editSession's guardNavigation and
// guardUnload). The prompt's Save is this page's own Save of every edited row.
describe('/settings/global leaving with unsaved changes', () => {
	const portRow = async () => {
		const port = (await screen.findByLabelText(/Port/)) as HTMLInputElement;
		return { port, row: port.closest('.row') as HTMLElement };
	};
	const navTo = (go: (h: string) => Promise<void>) =>
		guardNavigation({ willUnload: false, to: { url: new URL('http://hops.test/settings/icons') }, cancel: vi.fn(), type: 'link' }, go);
	beforeEach(() => {
		if (get(confirmModalState).isOpen) closeConfirmModal(false);
		resetEditSessionForTests();
	});
	afterEach(() => {
		if (get(confirmModalState).isOpen) closeConfirmModal(false);
		resetEditSessionForTests();
	});

	it('an edited row is flagged to the leave guard; Discard on the row, saving it or closing the page clears it', async () => {
		const { unmount } = render(Page);
		const { port, row } = await portRow();
		expect(get(pageUnsaved)).toBe(false);
		await fireEvent.input(port, { target: { value: '9090' } });
		await waitFor(() => expect(get(pageUnsaved)).toBe(true));
		await fireEvent.click(Array.from(row.querySelectorAll('button')).find((b) => b.textContent?.trim() === 'Discard')!);
		await waitFor(() => expect(get(pageUnsaved)).toBe(false));
		await fireEvent.input(port, { target: { value: '9090' } });
		await waitFor(() => expect(get(pageUnsaved)).toBe(true));
		unmount();
		expect(get(pageUnsaved)).toBe(false);
	});

	it("a saved value HOPS can't use (Save puts it right) is not an unsaved edit", async () => {
		listSettings.mockResolvedValue({ settings: [LOG, { ...PORT, chosen: true, unusable: "The saved value can't be used, so HOPS uses its default until you save this setting again. Use a whole number from 1 to 65535." }] });
		render(Page);
		await portRow();
		await Promise.resolve();
		expect(get(pageUnsaved)).toBe(false);
	});

	it('leaving asks Save / Discard / Stay; Save saves every edited row, then goes on', async () => {
		render(Page);
		const { port } = await portRow();
		await fireEvent.input(port, { target: { value: '9090' } });
		await fireEvent.change(screen.getByLabelText(/How much HOPS writes to its log/), { target: { value: 'debug' } });
		await waitFor(() => expect(get(pageUnsaved)).toBe(true));
		const go = vi.fn(async () => {});
		expect(navTo(go)).toBe(true);
		expect(get(confirmModalState).options).toMatchObject({ title: 'Unsaved changes', confirmText: 'Save', alternateText: 'Discard', cancelText: 'Stay' });
		closeConfirmModal(true);
		await waitFor(() => expect(go).toHaveBeenCalledWith('/settings/icons'));
		expect(save.mock.calls.map((c) => [c[0], String(c[1])]).sort()).toEqual([['log.level', 'debug'], ['server.port', '9090']]);
	});

	it('a Save in the leave prompt that fails stays here, with the edit kept and the reason shown', async () => {
		save.mockRejectedValueOnce(new Error('out of range'));
		render(Page);
		const { port, row } = await portRow();
		await fireEvent.input(port, { target: { value: '9' } });
		await waitFor(() => expect(get(pageUnsaved)).toBe(true));
		const go = vi.fn(async () => {});
		navTo(go);
		closeConfirmModal(true);
		await waitFor(() => expect(row.textContent).toContain('out of range'));
		await new Promise((r) => setTimeout(r, 0));
		expect(go).not.toHaveBeenCalled();
		expect(port.value).toBe('9');
		expect(get(pageUnsaved)).toBe(true);
	});

	it('Discard goes on without saving; Stay keeps the edit', async () => {
		render(Page);
		const { port } = await portRow();
		await fireEvent.input(port, { target: { value: '9090' } });
		await waitFor(() => expect(get(pageUnsaved)).toBe(true));
		const go = vi.fn(async () => {});
		navTo(go);
		closeConfirmModal(false); // Stay
		await new Promise((r) => setTimeout(r, 0));
		expect(go).not.toHaveBeenCalled();
		expect(port.value).toBe('9090');
		navTo(go);
		closeConfirmModal('alternate'); // Discard
		await waitFor(() => expect(go).toHaveBeenCalledWith('/settings/icons'));
		expect(save).not.toHaveBeenCalled();
	});

	it('a reload or close is held back (the browser asks) while a row is edited', async () => {
		render(Page);
		const { port } = await portRow();
		const e = new Event('beforeunload', { cancelable: true });
		guardUnload(e as BeforeUnloadEvent);
		expect(e.defaultPrevented).toBe(false);
		await fireEvent.input(port, { target: { value: '9090' } });
		await waitFor(() => expect(get(pageUnsaved)).toBe(true));
		const e2 = new Event('beforeunload', { cancelable: true });
		guardUnload(e2 as BeforeUnloadEvent);
		expect(e2.defaultPrevented).toBe(true);
	});
});

// Settings where 0 means off are a tick box; the amount (and its unit) shows only when ticked. Fixed
// units are static text after the box, like the byte settings' "MB", and the label no longer carries them.
describe('/settings/global tick boxes and units', () => {
	const IDLE = { key: 'auth.session_idle_hours', value: '0', default: '0', type: 'duration_hours', max: 8760, description: 'Idle sign-out', restartRequired: false, zeroOff: true };
	const EDIT = { key: 'editmode.idle_timeout_minutes', value: '0', default: '15', type: 'duration_minutes', max: 1440, description: 'Edit idle', restartRequired: false, zeroOff: true };
	const LIFE = { key: 'auth.session_lifetime_hours', value: '24', default: '8760', type: 'duration_hours', min: 1, max: 43800, description: 'Lifetime', restartRequired: false };
	const READ = { key: 'http.read_timeout_seconds', value: '1', default: '60', type: 'duration_seconds', min: 1, max: 3600, description: 'Read', restartRequired: true };
	const RATE = { key: 'auth.login_rate_limit_per_min', value: '20', default: '20', type: 'int', min: 1, max: 1000, description: 'Rate', restartRequired: false };
	const rowOf = (el: HTMLElement) => el.closest('.row') as HTMLElement;
	const saveOf = (row: HTMLElement) => Array.from(row.querySelectorAll('button')).find((b) => b.textContent?.trim() === 'Save') as HTMLButtonElement;

	it('0 shows an unticked box, no amount box, and no "Off" unit choice', async () => {
		listSettings.mockResolvedValue({ settings: [IDLE, EDIT] });
		render(Page);
		const idle = (await screen.findByLabelText('Sign out when unused for')) as HTMLInputElement;
		expect(idle.type).toBe('checkbox');
		expect(idle.checked).toBe(false);
		const row = rowOf(idle);
		expect(row.querySelector('select')).toBeNull();
		expect(row.querySelector('input[type="text"], input[type="number"]')).toBeNull();
		expect(row.textContent).toContain('Default');
		expect(row.textContent).toContain('Off');
		expect(((await screen.findByLabelText('Leave edit mode after')) as HTMLInputElement).type).toBe('checkbox');
	});

	it('ticking pre-fills the setting\'s default when it has one (15 minutes), else the smallest amount (1)', async () => {
		listSettings.mockResolvedValue({ settings: [IDLE, EDIT] });
		render(Page);
		const edit = (await screen.findByLabelText('Leave edit mode after')) as HTMLInputElement;
		await fireEvent.click(edit);
		const editAmount = screen.getByLabelText('Leave edit mode after: amount') as HTMLInputElement;
		expect(editAmount.value).toBe('15');
		expect(rowOf(edit).querySelector('.setting-unit')!.textContent).toBe('minutes');
		const idle = (await screen.findByLabelText('Sign out when unused for')) as HTMLInputElement;
		await fireEvent.click(idle);
		// Ruled: ticking idle sign-out offers 1 day (24 hours), not 1 hour.
		expect((screen.getByLabelText('Sign out when unused for: amount') as HTMLInputElement).value).toBe('1');
		const unit = rowOf(idle).querySelector('select') as HTMLSelectElement;
		expect(Array.from(unit.options).map((o) => o.value)).toEqual(['hours', 'days']);
		expect(unit.value).toBe('days');
		await fireEvent.click(saveOf(rowOf(idle)));
		await waitFor(() => expect(save).toHaveBeenCalledWith('auth.session_idle_hours', '24'));
	});

	it('ticked, an hours-or-days amount saves in hours; unticked saves 0', async () => {
		listSettings.mockResolvedValue({ settings: [{ ...IDLE, value: '48' }] });
		render(Page);
		const idle = (await screen.findByLabelText('Sign out when unused for')) as HTMLInputElement;
		expect(idle.checked).toBe(true);
		expect((screen.getByLabelText('Sign out when unused for: amount') as HTMLInputElement).value).toBe('2');
		expect((rowOf(idle).querySelector('select') as HTMLSelectElement).value).toBe('days');
		await fireEvent.click(idle);
		expect(rowOf(idle).classList.contains('dirty')).toBe(true);
		expect(rowOf(idle).querySelector('input[type="text"]')).toBeNull();
		await fireEvent.click(saveOf(rowOf(idle)));
		await waitFor(() => expect(save).toHaveBeenCalledWith('auth.session_idle_hours', '0'));
	});

	it('ticked, 0, empty or too big is refused on the row and never sent', async () => {
		listSettings.mockResolvedValue({ settings: [EDIT] });
		render(Page);
		const edit = (await screen.findByLabelText('Leave edit mode after')) as HTMLInputElement;
		await fireEvent.click(edit);
		const amount = screen.getByLabelText('Leave edit mode after: amount') as HTMLInputElement;
		const row = rowOf(edit);
		for (const [v, msg] of [['0', 'at least 1'], ['', 'Enter a number'], ['99999', 'at most 1,440']]) {
			await fireEvent.input(amount, { target: { value: v } });
			await fireEvent.click(saveOf(row));
			await waitFor(() => expect(row.textContent).toContain(msg));
		}
		expect(save).not.toHaveBeenCalled();
		await fireEvent.input(amount, { target: { value: '30' } });
		await fireEvent.click(saveOf(row));
		await waitFor(() => expect(save).toHaveBeenCalledWith('editmode.idle_timeout_minutes', '30'));
	});

	it('a fixed unit is static text after the box, described by it, and follows the value (1 second / 2 seconds)', async () => {
		listSettings.mockResolvedValue({ settings: [READ, RATE] });
		render(Page);
		// The HTTP timeouts are in Advanced, collapsed until opened.
		await fireEvent.click(await screen.findByRole('button', { name: /Show the 1 advanced settings/ }));
		const read = (await screen.findByLabelText(/Longest time for a browser to send/)) as HTMLInputElement;
		const unit = rowOf(read).querySelector('.setting-unit') as HTMLElement;
		expect(unit.textContent).toBe('second');
		expect(read.getAttribute('aria-describedby')).toBe(unit.id);
		expect(unit.previousElementSibling).toBe(read);
		await fireEvent.input(read, { target: { value: '2' } });
		await waitFor(() => expect(unit.textContent).toBe('seconds'));
		// The tag and the limits line say the unit too, big values in a bigger unit (the row is changed, so its
		// tag is "Changed (default …)"; the small print is the range alone).
		expect(rowOf(read).querySelector('.meta')!.textContent).toBe('Can be set from 1 second to 1 hour');
		expect(rowOf(read).querySelector('[data-testid="default-http.read_timeout_seconds"]')).toBeNull();
		expect(rowOf(read).querySelector('[data-testid="changed-http.read_timeout_seconds"]')!.textContent).toBe('Changed (default 1 minute)');
		// Counts have a unit too.
		const rate = (await screen.findByLabelText('Failed sign-ins allowed per minute')) as HTMLInputElement;
		expect(rowOf(rate).querySelector('.setting-unit')!.textContent).toBe('sign-ins');
		// Untouched, nothing saved: the tag says the default, and the small print only the range.
		expect(rowOf(rate).querySelector('[data-testid="default-auth.login_rate_limit_per_min"]')!.textContent).toBe('Default (20 sign-ins)');
		expect(rowOf(rate).querySelector('.meta-range')!.textContent).toBe('Can be set from 1 to 1,000 sign-ins');
	});

	// Ruling R30 (owner, 2026-12-09): the limits line of a count says "3 to 1,000 backups", and 1,000 or more has its
	// comma (Number of backups kept, owner "yes please use"; Largest backup you can upload, owner "ok": "1,024 MB").
	it('the limits lines, one form "from X to Y": 3 to 1,000 backups, 1 MB to 1,024 MB', async () => {
		const KEPT = { key: 'backup.count', value: '100', default: '100', type: 'int', min: 3, max: 1000, description: 'Kept', restartRequired: false };
		const UP = { key: 'upload.max_bytes_backup', value: String(500 * 1048576), default: String(500 * 1048576), type: 'bytes', min: 1048576, max: 1024 * 1048576, description: 'Up', restartRequired: false };
		listSettings.mockResolvedValue({ settings: [KEPT, UP] });
		render(Page);
		const kept = (await screen.findByLabelText('Number of backups kept')) as HTMLInputElement;
		expect(rowOf(kept).querySelector('.meta-range')!.textContent).toBe('Can be set from 3 to 1,000 backups');
		const up = (await screen.findByLabelText('Largest backup you can upload')) as HTMLInputElement;
		expect(rowOf(up).querySelector('.meta-range')!.textContent).toBe('Can be set from 1 MB to 1,024 MB');
	});

	it('Stay signed in for uses the hours/days selector: 365 days, never 8760 hours', async () => {
		// Saved: the tag says "Changed (default …)", and the small print only the range.
		listSettings.mockResolvedValue({ settings: [{ ...LIFE, value: '8760', chosen: true }] });
		render(Page);
		const life = (await screen.findByLabelText('Stay signed in for')) as HTMLInputElement;
		expect(life.value).toBe('365');
		expect((rowOf(life).querySelector('select') as HTMLSelectElement).value).toBe('days');
		expect(rowOf(life).querySelector('.meta')!.textContent).toBe('Can be set from 1 hour to 1,825 days');
		expect(rowOf(life).querySelector(`.label-text [data-testid="changed-${LIFE.key}"]`)!.textContent).toBe('Changed (default 365 days)');
		expect(rowOf(life).textContent).not.toContain('8760');
	});
});

describe('/settings/global restart, badges and Advanced', () => {
	const IDLE_HTTP = { key: 'http.idle_timeout_seconds', value: '120', default: '120', type: 'duration_seconds', min: 1, max: 3600, description: 'Idle', restartRequired: true, inUse: '120' };
	const RATE2 = { key: 'auth.login_rate_limit_per_min', value: '20', default: '20', type: 'int', min: 1, max: 1000, description: 'Rate', restartRequired: false };
	const INTERVAL = { key: 'status.check_interval_minutes', value: '5', default: '5', type: 'duration_minutes', min: 1, max: 1440, description: 'Interval', restartRequired: false };
	beforeEach(() => {
		if (get(confirmModalState).isOpen) closeConfirmModal(false);
	});

	it('the badge reads "Applies after restart" everywhere, with one tooltip', async () => {
		listSettings.mockResolvedValue({ settings: [LOG, { ...PORT, inUse: '8080' }] });
		render(Page);
		const port = await screen.findByLabelText(/Port/);
		const badge = rowBadge(port);
		expect(badge.textContent?.trim()).toBe('Applies after restart');
		expect(badge.getAttribute('title')).toBe('Saved now; HOPS uses it after it restarts');
		const intro = document.querySelector('.lede .badge')!;
		expect(intro.textContent?.trim()).toBe('Applies after restart');
		expect(intro.getAttribute('title')).toBe(badge.getAttribute('title'));
		expect(document.body.textContent).not.toMatch(/Takes effect on next restart|needs? a HOPS restart/);
	});

	it('the banner comes from the server, so it survives a reload; it lists row labels, not keys', async () => {
		listSettings.mockResolvedValue({ settings: [LOG, { ...PORT, value: '9090', inUse: '8080', pendingRestart: true }, IDLE_HTTP] });
		render(Page);
		const banner = await screen.findByTestId('restart-banner');
		expect(banner.textContent).toMatch(/Applies after restart:\s*Port HOPS answers on\. HOPS keeps using the old value until it restarts\./);
		expect(banner.textContent).not.toContain('server.port');
		expect((await screen.findByTestId('pending-server.port')).textContent).toContain('HOPS still uses 8080 until it restarts');
	});

	it('nothing pending: the panel says so, and Restart HOPS is still there', async () => {
		listSettings.mockResolvedValue({ settings: [LOG, { ...PORT, inUse: '8080' }] });
		render(Page);
		expect((await screen.findByTestId('restart-banner-empty')).textContent).toContain('Nothing you saved is waiting for a restart');
		expect(screen.getByRole('button', { name: 'Restart HOPS' })).toBeTruthy();
	});

	it('Restart HOPS asks first; Cancel restarts nothing; Restart waits for the new HOPS and says so', async () => {
		listSettings.mockResolvedValue({ settings: [LOG, { ...PORT, inUse: '8080' }, { ...IDLE_HTTP, value: '300', pendingRestart: true }] });
		const restart = api.restartHops as unknown as ReturnType<typeof vi.fn>;
		restart.mockResolvedValue({ restarting: true, bootId: 'old', message: '' });
		vi.mocked(waitForRestart).mockResolvedValue({ ok: true });
		render(Page);
		await fireEvent.click(await screen.findByRole('button', { name: 'Restart HOPS' }));
		await waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
		expect(get(confirmModalState).options?.title).toBe('Restart HOPS?');
		expect(get(confirmModalState).options?.message).toContain('Keep an idle connection open for');
		closeConfirmModal(false);
		await new Promise((r) => setTimeout(r, 0));
		expect(restart).not.toHaveBeenCalled();

		listSettings.mockResolvedValue({ settings: [LOG, { ...PORT, inUse: '8080' }, { ...IDLE_HTTP, value: '300', inUse: '300' }] });
		await fireEvent.click(screen.getByRole('button', { name: 'Restart HOPS' }));
		await waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
		closeConfirmModal(true);
		await waitFor(() => expect(restart).toHaveBeenCalledTimes(1));
		expect(vi.mocked(waitForRestart).mock.calls[0][0]).toBe('old');
		await waitFor(() => expect(screen.getByTestId('restart-status').textContent).toBe('HOPS restarted. Everything you saved is now in use.'));
		expect(await screen.findByTestId('restart-banner-empty')).toBeTruthy();
	});

	it('what is typed and not saved stays through a restart (Task 9.32, A32-3)', async () => {
		listSettings.mockResolvedValue({ settings: [LOG, { ...PORT, inUse: '8080' }, { ...IDLE_HTTP, value: '300', pendingRestart: true }] });
		(api.restartHops as unknown as ReturnType<typeof vi.fn>).mockResolvedValue({ restarting: true, bootId: 'old', message: '' });
		vi.mocked(waitForRestart).mockResolvedValue({ ok: true });
		render(Page);
		await fireEvent.change(await screen.findByLabelText(/How much HOPS writes to its log/), { target: { value: 'debug' } });
		listSettings.mockResolvedValue({ settings: [LOG, { ...PORT, inUse: '8080' }, { ...IDLE_HTTP, value: '300', inUse: '300' }] });
		await fireEvent.click(screen.getByRole('button', { name: 'Restart HOPS' }));
		await waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
		closeConfirmModal(true);
		await waitFor(() => expect(screen.getByTestId('restart-status').textContent).toBe('HOPS restarted. Everything you saved is now in use.'));
		expect(await screen.findByTestId('restart-banner-empty')).toBeTruthy();
		expect((screen.getByLabelText(/How much HOPS writes to its log/) as HTMLSelectElement).value).toBe('debug');
		expect(get(pageUnsaved)).toBe(true);
	});

	it('a setting changed in another tab before the restart is said, with Reload settings, while something typed here stays (R32-3)', async () => {
		const idle = { ...IDLE_HTTP, value: '300', pendingRestart: true };
		listSettings.mockResolvedValue({ settings: [LOG, { ...PORT, inUse: '8080' }, idle] });
		(api.restartHops as unknown as ReturnType<typeof vi.fn>).mockResolvedValue({ restarting: true, bootId: 'old', message: '' });
		vi.mocked(waitForRestart).mockResolvedValue({ ok: true });
		render(Page);
		await fireEvent.input(await screen.findByLabelText(/Port/), { target: { value: '9090' } });
		listSettings.mockResolvedValue({ settings: [{ ...LOG, value: 'debug' }, { ...PORT, inUse: '8080' }, { ...idle, inUse: '300', pendingRestart: false }] });
		await fireEvent.click(screen.getByRole('button', { name: 'Restart HOPS' }));
		await waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
		closeConfirmModal(true);
		await waitFor(() => expect(screen.getByTestId('restart-status').textContent).toBe('HOPS restarted. Everything you saved is now in use.'));
		expect((await screen.findByTestId('settings-changed-elsewhere')).textContent).toContain('These settings were changed in another tab. Reload to see them.');
		expect(screen.getByRole('button', { name: 'Reload settings' })).toBeTruthy();
		expect((screen.getByLabelText(/Port/) as HTMLInputElement).value).toBe('9090');
	});

	it("settings that can't be read after the restart: said as that, never as still not in use; Retry then says how it went (Task 9.32, A32-6)", async () => {
		listSettings.mockResolvedValue({ settings: [LOG, { ...PORT, inUse: '8080' }, { ...IDLE_HTTP, value: '300', pendingRestart: true }] });
		(api.restartHops as unknown as ReturnType<typeof vi.fn>).mockResolvedValue({ restarting: true, bootId: 'old', message: '' });
		vi.mocked(waitForRestart).mockResolvedValue({ ok: true });
		render(Page);
		await screen.findByLabelText(/Port/);
		listSettings.mockRejectedValueOnce(new HopsUnreachableError());
		await fireEvent.click(screen.getByRole('button', { name: 'Restart HOPS' }));
		await waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
		closeConfirmModal(true);
		await waitFor(() => expect(screen.getByTestId('restart-status').textContent).toBe("HOPS restarted, but this page couldn't read its settings (HOPS couldn't be reached), so it can't say whether what you saved is in use. Click Retry below."));
		expect(screen.getByText(/Couldn't load the latest settings: HOPS couldn't be reached/)).toBeTruthy();
		expect(document.querySelector('.groups.stale-data')).toBeTruthy();
		listSettings.mockResolvedValue({ settings: [LOG, { ...PORT, inUse: '8080' }, { ...IDLE_HTTP, value: '300', inUse: '300' }] });
		await fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
		await waitFor(() => expect(screen.getByTestId('restart-status').textContent).toBe('HOPS restarted. Everything you saved is now in use.'));
		expect(screen.queryByText(/Couldn't load the latest settings/)).toBeNull();
	});

	it('while the new start says HOPS is updating, Restart HOPS says so and for how long (R3.6b follow-up)', async () => {
		listSettings.mockResolvedValue({ settings: [LOG, { ...PORT, inUse: '8080' }] });
		(api.restartHops as unknown as ReturnType<typeof vi.fn>).mockResolvedValue({ restarting: true, bootId: 'old', message: '' });
		let onUpdating!: (s: number | null) => void;
		vi.mocked(waitForRestart).mockImplementationOnce((_b, opts) => ((onUpdating = opts!.onUpdating!), new Promise(() => {})));
		render(Page);
		await fireEvent.click(await screen.findByRole('button', { name: 'Restart HOPS' }));
		await waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
		closeConfirmModal(true);
		await waitFor(() => expect(onUpdating).toBeTypeOf('function'));
		onUpdating(200);
		await waitFor(() => expect(screen.getByTestId('restart-status').textContent).toBe('HOPS is updating (3 minutes 20 seconds so far).'));
		expect(screen.getByTestId('restart-status').getAttribute('role')).toBe('status');
		onUpdating(601);
		await waitFor(() => expect(screen.getByTestId('restart-status').textContent).toContain('This is taking longer than usual.'));
	});

	it('a restart that never comes back is said, with what to do (never silent)', async () => {
		listSettings.mockResolvedValue({ settings: [LOG, { ...PORT, inUse: '8080' }] });
		(api.restartHops as unknown as ReturnType<typeof vi.fn>).mockResolvedValue({ restarting: true, bootId: 'old', message: '' });
		vi.mocked(waitForRestart).mockResolvedValue({ ok: false, reason: 'timeout' });
		render(Page);
		await fireEvent.click(await screen.findByRole('button', { name: 'Restart HOPS' }));
		await waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
		closeConfirmModal(true);
		await waitFor(() => expect(screen.getByTestId('restart-status').textContent).toContain("HOPS hasn't answered for a minute"));
		expect(screen.getByTestId('restart-status').getAttribute('role')).toBe('alert');
	});

	it('a new port: "now answers at" only once HOPS was seen answering there', async () => {
		listSettings.mockResolvedValue({ settings: [LOG, { ...PORT, value: '9090', inUse: '8080', pendingRestart: true }] });
		(api.restartHops as unknown as ReturnType<typeof vi.fn>).mockResolvedValue({ restarting: true, bootId: 'old', message: '' });
		vi.mocked(waitForRestart).mockResolvedValue({ ok: false, reason: 'timeout' });
		vi.mocked(waitForAddress).mockResolvedValue(true);
		render(Page);
		await fireEvent.click(await screen.findByRole('button', { name: 'Restart HOPS' }));
		await waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
		expect(get(confirmModalState).options?.message).toContain('HOPS should then answer at http://localhost:9090/settings/global');
		closeConfirmModal(true);
		await waitFor(() => expect(screen.getByTestId('restart-status').textContent).toContain('HOPS restarted and now answers at its new address'));
		expect(vi.mocked(waitForAddress).mock.calls[0][0]).toBe('http://localhost:9090');
		// The probe asks for a start other than the one before the restart.
		expect(vi.mocked(waitForAddress).mock.calls[0][1]).toBe('old');
		expect(screen.getByTestId('restart-status').querySelector('a')!.getAttribute('href')).toBe('http://localhost:9090/settings/global');
	});

	// Task 166 fix round (owner): the page can check only a port that was waiting when the app was loaded
	// (its picture rule). Saved later (here: save the port, go to another settings page, come back),
	// Restart HOPS restarts at the click and says plainly to open the new address: never "hasn't been
	// seen answering", no reload, nothing kept for later.
	it('a port saved after the app loaded: restarts, skips the check, and gives the link', async () => {
		const first = render(Page); // the app loads: nothing waiting
		await screen.findByRole('button', { name: 'Restart HOPS' });
		first.unmount(); // another settings page
		listSettings.mockResolvedValue({ settings: [LOG, { ...PORT, value: '9090', inUse: '8080', pendingRestart: true }] });
		(api.restartHops as unknown as ReturnType<typeof vi.fn>).mockResolvedValue({ restarting: true, bootId: 'old', message: '' });
		vi.mocked(waitForRestart).mockResolvedValue({ ok: false, reason: 'timeout' });
		render(Page); // back again, no new document
		await fireEvent.click(await screen.findByRole('button', { name: 'Restart HOPS' }));
		await waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
		closeConfirmModal(true);
		await waitFor(() => expect(screen.getByTestId('restart-status').textContent).toContain('HOPS is starting again at its new address. In a few seconds, click http://localhost:9090/settings/global.'));
		const status = screen.getByTestId('restart-status');
		expect(status.querySelector('a')!.getAttribute('href')).toBe('http://localhost:9090/settings/global');
		expect(status.textContent).toContain('A firewall may block port 9090');
		expect(status.textContent).not.toMatch(/hasn't (been seen|heard)/);
		expect(vi.mocked(waitForAddress)).not.toHaveBeenCalled();
		expect(api.restartHops).toHaveBeenCalledTimes(1);
		expect(sessionStorage.length).toBe(0);
	});

	it('a check the browser refused is said at once, never as "not seen"', async () => {
		listSettings.mockResolvedValue({ settings: [LOG, { ...PORT, value: '9090', inUse: '8080', pendingRestart: true }] });
		(api.restartHops as unknown as ReturnType<typeof vi.fn>).mockResolvedValue({ restarting: true, bootId: 'old', message: '' });
		// S1: the wait here is still going (never answers in this test): the message must not wait for it.
		vi.mocked(waitForRestart).mockImplementation(() => new Promise(() => {}));
		vi.mocked(waitForAddress).mockImplementation(async (origin) => {
			document.dispatchEvent(Object.assign(new Event('securitypolicyviolation'), { blockedURI: `${origin}/api/restart-probe.png?not=old` }));
			return false;
		});
		render(Page);
		await fireEvent.click(await screen.findByRole('button', { name: 'Restart HOPS' }));
		await waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
		closeConfirmModal(true);
		await waitFor(() => expect(screen.getByTestId('restart-status').textContent).toContain('HOPS is starting again at its new address.'));
		expect(screen.getByTestId('restart-status').textContent).not.toMatch(/hasn't (been seen|heard)/);
	});

	// Phase 3.6e (3.6c dispatch item 8): a restart that also moves the port while a restore waits. The new start updates
	// first, and the new-port check sees it doing so: Restart HOPS says it is updating and for how long, never "hasn't
	// heard from it for a minute", and says where HOPS answers once it is ready.
	it('a new port where the new start is still updating: says HOPS is updating and for how long, then where it answers', async () => {
		listSettings.mockResolvedValue({ settings: [LOG, { ...PORT, value: '9090', inUse: '8080', pendingRestart: true }] });
		(api.restartHops as unknown as ReturnType<typeof vi.fn>).mockResolvedValue({ restarting: true, bootId: 'old', message: '' });
		vi.mocked(waitForRestart).mockResolvedValue({ ok: false, reason: 'timeout' });
		let onUpdating!: (s: number) => void;
		let ready!: (ok: boolean) => void;
		vi.mocked(waitForAddress).mockImplementationOnce((_o, _b, opts) => ((onUpdating = opts!.onUpdating!), new Promise((r) => (ready = r))));
		render(Page);
		await fireEvent.click(await screen.findByRole('button', { name: 'Restart HOPS' }));
		await waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
		closeConfirmModal(true);
		await waitFor(() => expect(onUpdating).toBeTypeOf('function'));
		onUpdating(75);
		await waitFor(() => expect(screen.getByTestId('restart-status').textContent).toBe('HOPS is updating (1 minute 15 seconds so far).'));
		expect(screen.getByTestId('restart-status').textContent).not.toMatch(/hasn't (been seen|heard)/);
		ready(true);
		await waitFor(() => expect(screen.getByTestId('restart-status').textContent).toContain('HOPS restarted and now answers at its new address'));
	});

	// Review 3.6e F4: the new start updated at the new port, then couldn't start safely (a waiting restore that failed,
	// say) and serves its can't-start page there, which answers the probe as such. The page says the true state (HOPS
	// restarted there but couldn't start safely) and where to look, never "hasn't heard from it" or "hasn't been seen".
	it('a new port where the new start updated, then could not start safely: says so, with where to look', async () => {
		listSettings.mockResolvedValue({ settings: [LOG, { ...PORT, value: '9090', inUse: '8080', pendingRestart: true }] });
		(api.restartHops as unknown as ReturnType<typeof vi.fn>).mockResolvedValue({ restarting: true, bootId: 'old', message: '' });
		vi.mocked(waitForRestart).mockResolvedValue({ ok: false, reason: 'timeout' });
		let onUpdating!: (s: number) => void;
		let answered!: (o: boolean | 'refused') => void;
		vi.mocked(waitForAddress).mockImplementationOnce((_o, _b, opts) => ((onUpdating = opts!.onUpdating!), new Promise((r) => (answered = r))));
		render(Page);
		await fireEvent.click(await screen.findByRole('button', { name: 'Restart HOPS' }));
		await waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
		closeConfirmModal(true);
		await waitFor(() => expect(onUpdating).toBeTypeOf('function'));
		onUpdating(120);
		await waitFor(() => expect(screen.getByTestId('restart-status').textContent).toBe('HOPS is updating (2 minutes so far).'));
		answered('refused');
		await waitFor(() => expect(screen.getByTestId('restart-status').getAttribute('role')).toBe('alert'));
		const status = screen.getByTestId('restart-status');
		expect(status.textContent!.replace(/\s+/g, ' ').trim()).toBe(
			"HOPS restarted at its new address, http://localhost:9090/settings/global, but couldn't start safely. Open that address and sign in there to see what happened and what to do."
		);
		expect(status.querySelector('a')!.getAttribute('href')).toBe('http://localhost:9090/settings/global');
		expect(status.textContent).not.toMatch(/hasn't (been seen|heard)/);
	});

	it('a new port never seen answering: says it should, with the exact steps (never "answers")', async () => {
		listSettings.mockResolvedValue({ settings: [LOG, { ...PORT, value: '9090', inUse: '8080', pendingRestart: true }] });
		(api.restartHops as unknown as ReturnType<typeof vi.fn>).mockResolvedValue({ restarting: true, bootId: 'old', message: '' });
		vi.mocked(waitForRestart).mockResolvedValue({ ok: false, reason: 'timeout' });
		vi.mocked(waitForAddress).mockResolvedValue(false);
		render(Page);
		await fireEvent.click(await screen.findByRole('button', { name: 'Restart HOPS' }));
		await waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
		closeConfirmModal(true);
		await waitFor(() => expect(screen.getByTestId('restart-status').textContent).toContain('HOPS should now answer at'));
		const status = screen.getByTestId('restart-status');
		expect(status.getAttribute('role')).toBe('alert');
		expect(status.textContent).not.toContain('now answers at');
		const words = status.textContent!.replace(/\s+/g, ' ');
		expect(words).toContain('A firewall may block port 9090');
		expect(words).toContain('sudo ufw allow 9090');
		expect(words).toContain('a reverse proxy may need to forward to port 9090');
		expect(words).toContain('restart it the way you installed it (Other ways to restart HOPS, below)');
		expect(status.querySelectorAll('ol > li')).toHaveLength(3);
	});

	it('a start that fell back to the last port that worked is shown at the top', async () => {
		listSettings.mockResolvedValue({ settings: [LOG, PORT], runtime: { fallbackText: "HOPS couldn't use the saved port 9000 when it started" } });
		render(Page);
		expect((await screen.findByTestId('listen-fallback')).textContent).toContain("couldn't use the saved port 9000");
	});

	it('Advanced is collapsed until opened; a link to it opens it', async () => {
		listSettings.mockResolvedValue({ settings: [LOG, IDLE_HTTP] });
		render(Page);
		const toggle = await screen.findByRole('button', { name: /Show the 1 advanced settings/ });
		expect(toggle.getAttribute('aria-expanded')).toBe('false');
		expect(screen.queryByLabelText(/Keep an idle connection open for/)).toBeNull();
		await fireEvent.click(toggle);
		expect(screen.getByLabelText(/Keep an idle connection open for/)).toBeTruthy();
		await fireEvent.click(screen.getByRole('button', { name: /Hide the 1 advanced settings/ }));
		expect(screen.queryByLabelText(/Keep an idle connection open for/)).toBeNull();
		// The sidebar's link to Advanced opens it.
		// Its settings are drawn before the page moves: with them the page is long enough to bring it to the top (F7).
		const drawn: boolean[] = [];
		document.getElementById('advanced')!.scrollIntoView = () => { drawn.push(!!screen.queryByLabelText(/Keep an idle connection open for/)); };
		jumpToGroup('advanced');
		expect(drawn).toEqual([true]);
	});

	it('opened at Advanced (its address ends in #advanced): opened, and drawn before the page moves to it', async () => {
		listSettings.mockResolvedValue({ settings: [LOG, IDLE_HTTP] });
		const drawn: boolean[] = [];
		// (jsdom has no scrollIntoView)
		HTMLElement.prototype.scrollIntoView = function (this: HTMLElement) {
			if (this.id === 'advanced') drawn.push(!!screen.queryByLabelText(/Keep an idle connection open for/));
		};
		location.hash = '#advanced';
		try {
			render(Page);
			await waitFor(() => expect(drawn.length).toBeGreaterThan(0));
			expect(drawn[0]).toBe(true);
			expect(screen.getByRole('button', { name: /Hide the 1 advanced settings/ })).toHaveAttribute('aria-expanded', 'true');
		} finally {
			delete (HTMLElement.prototype as Partial<HTMLElement>).scrollIntoView;
			history.replaceState(null, '', location.pathname);
		}
	});

	it('no row carries a "Default for dashboards" tag: the description says a dashboard can choose differently', async () => {
		const SAYS = 'How often HOPS checks each tile. A dashboard can choose differently in its settings.';
		listSettings.mockResolvedValue({ settings: [LOG, { ...INTERVAL, description: SAYS }] });
		render(Page);
		const interval = await screen.findByLabelText(/Check every/);
		expect(document.body.textContent).not.toContain('Default for dashboards');
		expect(rowOf2(interval).querySelector('.desc')!.textContent).toBe(SAYS);
		// Its only tag is "Default (…)" (nothing is saved for it).
		expect([...rowOf2(interval).querySelectorAll('.badge')].map((b) => b.textContent?.trim())).toEqual(['Default (5 minutes)']);
		// Big values in a bigger unit: 1440 minutes is "1 day". The default isn't said twice.
		expect(rowOf2(interval).querySelector('.meta-range')!.textContent).toBe('Can be set from 1 minute to 1 day');
	});

	it('the default is always on the top line, in the tag beside the name: "Default (…)" or "Changed (default …)"; the small print never says it', async () => {
		listSettings.mockResolvedValue({ settings: [INTERVAL, { ...RATE2, chosen: true }, LOG] });
		render(Page);
		const interval = (await screen.findByLabelText(/Check every/)) as HTMLInputElement;
		const row = rowOf2(interval);
		const tags = () => [...row.querySelectorAll('.label-text .badge')].map((b) => b.textContent?.trim());
		const small = () => row.querySelector('.meta')?.textContent;
		expect(row.querySelector('[data-testid="default-status.check_interval_minutes"]')!.textContent).toBe('Default (5 minutes)');
		expect(tags()).toEqual(['Default (5 minutes)']);
		expect(small()).toBe('Can be set from 1 minute to 1 day');
		// Typed in, not saved: the tag in the same place says "Changed" and still the default.
		await fireEvent.input(interval, { target: { value: '7' } });
		await waitFor(() => expect(tags()).toEqual(['Changed (default 5 minutes)']));
		const changed = row.querySelector('[data-testid="changed-status.check_interval_minutes"]')!;
		expect(changed.className).toBe('badge badge--neutral badge--pill');
		expect(changed.getAttribute('title')).toBe('You have changed this setting here and not saved it yet');
		expect(small()).toBe('Can be set from 1 minute to 1 day');
		// Discard: back to "Default (…)".
		await fireEvent.click(Array.from(row.querySelectorAll('button')).find((b) => b.textContent?.trim() === 'Discard')!);
		await waitFor(() => expect(tags()).toEqual(['Default (5 minutes)']));
		expect(small()).toBe('Can be set from 1 minute to 1 day');
		// A saved setting is "Changed", even at the default's own number.
		const rate = rowOf2(screen.getByLabelText('Failed sign-ins allowed per minute'));
		expect(rate.querySelector('[data-testid="default-auth.login_rate_limit_per_min"]')).toBeNull();
		const saved = rate.querySelector('.label-text [data-testid="changed-auth.login_rate_limit_per_min"]')!;
		expect(saved.textContent).toBe('Changed (default 20 sign-ins)');
		expect(saved.getAttribute('title')).toBe('A value is saved for this setting, so HOPS uses it and not its default');
		expect(rate.querySelector('.meta')!.textContent).toBe('Can be set from 1 to 1,000 sign-ins');
		// Reset to default, not saved yet: still "Changed" (the saved value is still the admin's own until Save),
		// and the row says what Save will do.
		await fireEvent.click(Array.from(rate.querySelectorAll('button')).find((b) => b.textContent?.trim() === 'Reset to default')!);
		await waitFor(() => expect(rate.querySelector('[data-testid="reset-pending-auth.login_rate_limit_per_min"]')?.textContent?.trim()).toBe('Not saved yet. Click Save to go back to the default.'));
		expect(rate.querySelector('[data-testid="changed-auth.login_rate_limit_per_min"]')!.textContent).toBe('Changed (default 20 sign-ins)');
		expect(rate.querySelector('[data-testid="default-auth.login_rate_limit_per_min"]')).toBeNull();
		// A choice has no range: its tag, and no small print at all.
		const log = rowOf2(screen.getByLabelText(/How much HOPS writes to its log/));
		expect(log.querySelector('[data-testid="default-log.level"]')).not.toBeNull();
		expect(log.querySelector('.meta')!.childElementCount).toBe(0);
		// Every row has exactly one of the two tags, and no small print says the default.
		for (const r of document.querySelectorAll('.row[data-setting]')) {
			const key = r.getAttribute('data-setting')!;
			expect(r.querySelectorAll(`.label-text [data-testid="default-${key}"], .label-text [data-testid="changed-${key}"]`).length, key).toBe(1);
			expect(r.querySelector('.meta')?.textContent ?? '', key).not.toMatch(/default/i);
		}
	});

	it('Listen on shows its two choices, and is read-only while --host decides', async () => {
		const LISTEN = { key: 'server.listen', value: 'all', default: 'all', type: 'enum', enum: ['all', 'local'], description: 'Listen', restartRequired: true, inUse: 'all' };
		listSettings.mockResolvedValue({ settings: [PORT, LISTEN], runtime: { hostOverride: '127.0.0.1' } });
		render(Page);
		const sel = (await screen.findByLabelText(/Listen on/)) as HTMLSelectElement;
		expect(Array.from(sel.options).map((o) => o.textContent?.trim())).toEqual(['Every network connection', 'This computer only']);
		expect(sel.disabled).toBe(true);
		expect((await screen.findByTestId('read-only-server.listen')).textContent).toContain('--host 127.0.0.1');
		// One look for a row that can't be changed, whatever the reason; a row that can is not marked.
		expect(rowOf2(sel).classList.contains('unavailable')).toBe(true);
		expect(rowOf2(sel).querySelector('.label-text .unavailable-why')!.textContent?.trim()).toBe('— set by --host when HOPS starts');
		expect(rowOf2(screen.getByLabelText(/Port HOPS answers on/)).classList.contains('unavailable')).toBe(false);
		expect(rowOf2(screen.getByLabelText(/Port HOPS answers on/)).querySelector('.unavailable-why')).toBeNull();
	});

	// The page's own restart starts HOPS with the same command, --host included, so no text here sends the admin to it. On Linux
	// the steps are only here, and DEPLOY-DETAILS.md points to them: --host is in the service itself, so it is opened with --full ("systemctl
	// edit" alone opens an empty file for additions; Task 8.74). For Windows and a Mac, whose service has nothing to change, what is
	// typed is the install command with an option, which is DEPLOY-DETAILS.md's.
	it.each([
		['linux', 'To choose here, remove --host 127.0.0.1 from the command that starts HOPS, then stop HOPS and start it again. ' +
			'For a service on Linux: in a terminal on the computer HOPS runs on, type sudo systemctl edit --full hops. In the line that starts with ExecStart, delete --host 127.0.0.1. ' +
			'Save and close the file, then type sudo systemctl restart hops.',
			'DEPLOY-DETAILS.md', 'Options: decide before you type the command', 'On Linux, the note on the **Listen on** row says how to take it out of the service.'],
		['windows', 'If you start HOPS yourself: stop it, remove --host 127.0.0.1 from the command that starts it, and start it again. Then you can choose here. ' +
			'If the install command made the service HOPS server, that service keeps the address. To change it, open PowerShell as administrator on the computer HOPS runs on ' +
			'(click Start, type powershell, click Run as administrator on the right, then click Yes), and type the install command with --host and another address at its end, such as 0.0.0.0 for every network connection. ' +
			'DEPLOY-DETAILS.md has that command, under Options on Windows. It also upgrades HOPS if there is a newer version.',
			'DEPLOY-DETAILS.md', 'Options on Windows', '`--host 192.168.1.10`'],
		['darwin', 'If you start HOPS yourself: stop it, remove --host 127.0.0.1 from the command that starts it, and start it again. Then you can choose here. ' +
			'If the install command made the service lan.hops.server, that service keeps the address. To change it, open Terminal on the computer HOPS runs on ' +
			'(press Cmd+Space, type terminal and press Return), and type the install command with --host and another address at its end, such as 0.0.0.0 for every network connection. ' +
			'DEPLOY-DETAILS.md has that command, under Options on a Mac. It also upgrades HOPS if there is a newer version.',
			'DEPLOY-DETAILS.md', 'Options on a Mac', 'bash -s -- <option>']
	])('--host decides: how to choose again when HOPS runs on %s', async (os, how, file, section, inGuide) => {
		const LISTEN = { key: 'server.listen', value: 'all', default: 'all', type: 'enum', enum: ['all', 'local'], description: 'Listen', restartRequired: true, inUse: 'all' };
		listSettings.mockResolvedValue({ settings: [PORT, LISTEN], runtime: { os, hostOverride: '127.0.0.1' } });
		render(Page);
		const note = (await screen.findByTestId('read-only-server.listen')).textContent!.replace(/\s+/g, ' ').trim();
		expect(note).toBe(`HOPS was started with --host 127.0.0.1, which decides where it listens, so this has no effect. ${how}`);
		const guide = readFileSync(resolve(process.cwd(), `../${file}`), 'utf8').split(`# ${section}\n`)[1].split(/\n#{2,4} /)[0];
		expect(guide.replace(/\s+/g, ' ')).toContain(inGuide);
	});

	it('in a container Listen on is unavailable too, its name saying why', async () => {
		const LISTEN = { key: 'server.listen', value: 'all', default: 'all', type: 'enum', enum: ['all', 'local'], description: 'Listen', restartRequired: true, inUse: 'all' };
		listSettings.mockResolvedValue({ settings: [PORT, LISTEN], runtime: { container: true, portMapped: true } });
		render(Page);
		const sel = (await screen.findByLabelText(/Listen on/)) as HTMLSelectElement;
		expect(sel.disabled).toBe(true);
		expect(rowOf2(sel).querySelector('.label-text .unavailable-why')!.textContent?.trim()).toBe('— set by your container');
	});
});

function rowOf2(el: HTMLElement): HTMLElement {
	return el.closest('.row') as HTMLElement;
}
function rowBadge(el: HTMLElement): HTMLElement {
	return rowOf2(el).querySelector('.badge') as HTMLElement;
}

describe('/settings/global Date and time style', () => {
	const STYLE = { key: 'display.date_style', value: 'named', default: 'named', type: 'enum', enum: ['named', 'numeric', 'iso', 'us'], description: "How every date and time in HOPS looks, for everyone, each shown in the viewer's own time zone.", restartRequired: false };

	it('offers each style as the time now in that style', async () => {
		listSettings.mockResolvedValue({ settings: [STYLE] });
		render(Page);
		const sel = (await screen.findByLabelText(/Date and time style/)) as HTMLSelectElement;
		const labels = Array.from(sel.options).map((o) => o.textContent ?? '');
		expect(labels[0]).toMatch(/^\d{1,2} [A-Z][a-z]{2} \d{4}, \d{2}:\d{2}$/);
		expect(labels[1]).toMatch(/^\d{2}\/\d{2}\/\d{4} \d{2}:\d{2}$/);
		expect(labels[2]).toMatch(/^\d{4}-\d{2}-\d{2} \d{2}:\d{2}$/);
		expect(labels[3]).toMatch(/^[A-Z][a-z]{2} \d{1,2}, \d{4}, \d{1,2}:\d{2} [AP]M$/);
	});

	it("Task 162 L3: says, in HOPS's words, when a saved number can't be used and the default is in use", async () => {
		listSettings.mockResolvedValue({ settings: [LOG, { ...PORT, chosen: true, unusable: "The saved value can't be used, so HOPS uses its default until you save this setting again. Use a whole number from 1 to 65535." }] });
		render(Page);
		await waitFor(() => expect(document.querySelector('.adjusted-banner')).toBeTruthy());
		const banner = document.querySelector('.adjusted-banner') as HTMLElement;
		expect(banner.textContent).toContain('Port HOPS answers on: the saved value can\'t be used, so HOPS uses its default until you save this setting again. Use a whole number from 1 to 65535.');
		expect(screen.getByTestId('unusable-server.port')).toHaveTextContent("The saved value can't be used, so HOPS uses its default until you save this setting again. Use a whole number from 1 to 65535.");
	});

	it('says when a saved style this HOPS doesn\'t offer can\'t be used', async () => {
		listSettings.mockResolvedValue({ settings: [{ ...STYLE, chosen: true, unusable: "The saved value can't be used, so HOPS uses its default until you save this setting again. Choose one of the styles in the list." }] });
		render(Page);
		await screen.findByLabelText(/Date and time style/);
		const banner = document.querySelector('.adjusted-banner') as HTMLElement;
		expect(banner.textContent).toContain("Some saved settings can't be used as they are. Save each one again to put it right.");
		expect(banner.textContent).toContain('Date and time style: the saved value can\'t be used, so HOPS uses its default until you save this setting again. Choose one of the styles in the list.');
	});
});

// Tenet 13 (Task 170): one HOPS time zone, set here, filled in from the computer HOPS runs on. Task 182: the row
// shows its zone as a label, and the map under it (always shown) is the one way to choose. Task 185: the label says the
// zone's hour, never its name: one short line, "UTC+10" (owner, 2026-11-26); the tick box under the map says the summer
// time.
describe('/settings/global: Time zone', () => {
	const ZONES = ['America/New_York', 'Asia/Tokyo', 'Australia/Sydney', 'Europe/London', 'Europe/Paris', 'UTC'];
	const TZ = {
		key: 'time.zone', type: 'time_zone', value: 'Australia/Sydney', default: 'Australia/Sydney', description: 'Time zone',
		restartRequired: false, zones: ZONES, fromComputer: true
	};
	const label = () => screen.findByTestId('time-zone-label');
	const rowOf = (el: HTMLElement) => el.closest('.row') as HTMLElement;
	const button = (row: HTMLElement, name: string) =>
		Array.from(row.querySelectorAll('button')).find((b) => b.textContent?.trim() === name) as HTMLButtonElement | undefined;
	let rect: ReturnType<typeof vi.spyOn>;
	beforeEach(() => {
		// The map drawn at its own size: a click at (x, y) is the map's (x, y).
		rect = vi.spyOn(SVGElement.prototype, 'getBoundingClientRect').mockReturnValue({
			left: 0, top: 0, width: 3600, height: HEIGHT, right: 3600, bottom: HEIGHT, x: 0, y: 0, toJSON: () => ({})
		} as DOMRect);
	});
	afterEach(() => rect.mockRestore());

	const SYDNEY = /^UTC\+10$/;
	const LONDON = /^UTC$/;
	const NEW_YORK = /^UTC-5$/;
	// The English Midlands (1.5°W 53°N), where the map draws it (Mercator's, as the generator projects it).
	const [MX, MY] = project(-1.5, 53) as [number, number];
	/** The chosen time zone's areas (Task 185: the whole time zone is marked, not one area). */
	const chosenAreas = () => [...document.querySelectorAll('[data-chosen-area]')].map((p) => p.getAttribute('data-chosen-area'));

	it('a saved zone says "Changed (default …)" beside the name, with the default\'s hours; pointing at it says the default is the computer\'s zone', async () => {
		listSettings.mockResolvedValue({ settings: [{ ...TZ, value: 'America/New_York', fromComputer: undefined, chosen: true }] });
		render(Page);
		const row = (await label()).closest('[data-setting-row]') as HTMLElement;
		await screen.findByTestId('zone-map-frame');
		const tag = row.querySelector('.label-text [data-testid="changed-time.zone"]')!;
		await waitFor(() => expect(tag.textContent).toBe('Changed (default UTC+10, with summer time)'));
		expect(tag.getAttribute('title')).toBe('A value is saved for this setting, so HOPS uses it and not its default. The default is the time zone of the computer HOPS runs on.');
		// Said in plain view too, not only when the tag is pointed at (owner 2026-12-04).
		expect(screen.getByTestId('time-zone-default-from').textContent).toContain('The default is the time zone of the computer HOPS runs on.');
		expect(row.querySelector('[data-testid="default-time.zone"]')).toBeNull();
		// No small print: the default is never said under the box.
		expect(row.querySelector('.meta')!.childElementCount).toBe(0);
		expect(row.textContent).not.toMatch(/Australia|Sydney|New_York/);
	});

	it('a saved zone on a HOPS that couldn\'t read its computer\'s zone: the tag says UTC, and pointing at it says why', async () => {
		listSettings.mockResolvedValue({ settings: [{ ...TZ, value: 'America/New_York', default: 'UTC', fromComputer: undefined, chosen: true, computerUnread: true }] });
		render(Page);
		const row = (await label()).closest('[data-setting-row]') as HTMLElement;
		await screen.findByTestId('zone-map-frame');
		const tag = row.querySelector('.label-text [data-testid="changed-time.zone"]')!;
		await waitFor(() => expect(tag.textContent).toBe('Changed (default UTC, no summer time)'));
		expect(tag.getAttribute('title')).toBe("A value is saved for this setting, so HOPS uses it and not its default. The default is UTC, because HOPS couldn't read the time zone of the computer it runs on.");
		expect(screen.getByTestId('time-zone-default-from').textContent).toContain("The default is UTC, because HOPS couldn't read the time zone of the computer it runs on.");
	});

	it('the zone is a label in the row (its hours, never its name), the map is always shown under it; no box, no list, no Pick on the map', async () => {
		listSettings.mockResolvedValue({ settings: [TZ] });
		render(Page);
		const l = await label();
		expect(l.textContent?.trim()).toMatch(SYDNEY);
		await screen.findByTestId('zone-map-frame');
		expect(l.textContent?.trim()).toMatch(SYDNEY);
		// The default says its hours too, never the zone's name.
		const row0 = l.closest('[data-setting-row]') as HTMLElement;
		// The tag gives the default, and the note says it is the computer's; no small print.
		expect(row0.querySelector('[data-testid="default-time.zone"]')!.textContent).toBe('Default (UTC+10, with summer time)');
		expect(row0.querySelector('[data-testid="time-zone-from-computer"]')!.textContent).toContain('Taken from the computer HOPS runs on.');
		expect(row0.querySelector('.meta')!.childElementCount).toBe(0);
		expect(row0.textContent).not.toMatch(/Australia|Sydney/);
		// The row's value, where every row shows it. Read out when it changes, not at each minute's turn.
		expect(l.closest('.row-control')).toBeTruthy();
		expect(l.getAttribute('aria-live')).toBeNull();
		const said = screen.getByTestId('time-zone-said');
		expect(said.getAttribute('aria-live')).toBe('polite');
		expect(said.textContent).toBe('');
		// The row is named Time zone.
		const row = l.closest('[data-setting-row]') as HTMLElement;
		expect(row.getAttribute('role')).toBe('group');
		expect(document.getElementById(row.getAttribute('aria-labelledby')!)?.textContent).toBe('Time zone');
		const map = await screen.findByTestId('zone-map');
		// Under the row, in the same panel of settings, with nothing to open or close.
		expect(map.parentElement?.classList.contains('setting-rows')).toBe(true);
		expect(row.nextElementSibling).toBe(map);
		// No box and no list: the one input is the summer-time tick box (Task 185).
		expect(rowOf(l).querySelector('input:not([type="checkbox"]), datalist')).toBeNull();
		expect(screen.queryByRole('button', { name: /Pick on the map|Hide the map|Close the map/ })).toBeNull();
		// Where it came from is the row's note, not the label (owner, 2026-11-26: "Short label").
		expect(screen.getByTestId('time-zone-from-computer').textContent).toContain('Taken from the computer HOPS runs on.');
		// The map's data is asked for once, as the row shows.
		await screen.findByTestId('zone-map-frame');
		expect(loadMap).toHaveBeenCalledTimes(1);
		// A real zone from the computer: nothing to confirm, so nothing to save until it changes.
		expect(button(rowOf(l), 'Save')!.disabled).toBe(true);
		expect(button(rowOf(l), 'Discard')!.disabled).toBe(true);
	});

	it('a click on the map changes the label and the row shows unsaved; Save saves it; nothing is stored before', async () => {
		listSettings.mockResolvedValue({ settings: [TZ] });
		render(Page);
		const l = await label();
		const frame = await screen.findByTestId('zone-map-frame');
		expect(chosenAreas()).toContain('Australia/Sydney');
		expect(chosenAreas()).toContain('Australia/Melbourne');
		await fireEvent.click(frame, { clientX: MX, clientY: MY });
		expect(l.textContent?.trim()).toMatch(LONDON);
		expect(chosenAreas()).toContain('Europe/London');
		expect(chosenAreas()).toContain('Europe/Dublin');
		expect(rowOf(l).classList.contains('dirty')).toBe(true);
		expect(screen.getByTestId('time-zone-said').textContent).toBe('Time zone: UTC, with summer time');
		expect(save).not.toHaveBeenCalled();
		await fireEvent.click(button(rowOf(l), 'Save')!);
		await waitFor(() => expect(save).toHaveBeenCalledWith('time.zone', 'Europe/London'));
		await waitFor(() => expect(screen.queryByTestId('time-zone-from-computer')).toBeNull());
		await waitFor(() => expect(rowOf(l).classList.contains('dirty')).toBe(false));
		expect(l.textContent?.trim()).toMatch(LONDON);
	});

	it('the summer-time tick box: ticked from the zone; unticked, the row takes that hour with no summer time; ticked again, back', async () => {
		listSettings.mockResolvedValue({ settings: [{ ...TZ, zones: [...ZONES, 'Australia/Brisbane'] }] });
		render(Page);
		const l = await label();
		await screen.findByTestId('zone-map-frame');
		const box = await screen.findByRole('checkbox', { name: 'Change the clock for summer time' });
		expect((box as HTMLInputElement).checked).toBe(true);
		expect((box as HTMLInputElement).disabled).toBe(false);
		await fireEvent.click(box);
		// The label stays the hour; the read-out says the summer time.
		expect(l.textContent?.trim()).toMatch(SYDNEY);
		expect(screen.getByTestId('time-zone-said').textContent).toBe('Time zone: UTC+10, no summer time');
		expect((box as HTMLInputElement).checked).toBe(false);
		expect(rowOf(l).classList.contains('dirty')).toBe(true);
		await fireEvent.click(box);
		expect(l.textContent?.trim()).toMatch(SYDNEY);
		await fireEvent.click(box);
		await fireEvent.click(button(rowOf(l), 'Save')!);
		// The real zone for that hour with no summer time (tenet 13), never a bare offset.
		await waitFor(() => expect(save).toHaveBeenCalledWith('time.zone', 'Australia/Brisbane'));
	});

	it('review 1, finding 1: a saved link zone with summer time (Europe/Amsterdam) unticks to that hour with none, and ticks back', async () => {
		listSettings.mockResolvedValue({ settings: [{ ...TZ, value: 'Europe/Amsterdam', fromComputer: undefined, zones: [...ZONES, 'Europe/Amsterdam', 'Africa/Algiers'] }] });
		render(Page);
		const l = await label();
		await screen.findByTestId('zone-map-frame');
		const box = (await screen.findByRole('checkbox', { name: 'Change the clock for summer time' })) as HTMLInputElement;
		expect(box.checked).toBe(true);
		await fireEvent.click(box);
		expect(box.checked).toBe(false);
		expect(screen.getByTestId('time-zone-said').textContent).toBe('Time zone: UTC+1, no summer time');
		expect(button(rowOf(l), 'Save')!.disabled).toBe(false);
		await fireEvent.click(box);
		expect(screen.getByTestId('time-zone-said').textContent).toBe('Time zone: UTC+1, with summer time');
		expect(button(rowOf(l), 'Save')!.disabled).toBe(true);
	});

	it('review 1, finding 3: Discard forgets the place clicked, so ticking again never brings back a discarded place', async () => {
		listSettings.mockResolvedValue({
			settings: [{ ...TZ, value: 'America/Halifax', fromComputer: undefined, zones: [...ZONES, 'America/Halifax', 'America/Santiago', 'America/Barbados'] }]
		});
		render(Page);
		const l = await label();
		const frame = await screen.findByTestId('zone-map-frame');
		const [cx, cy] = project(-70.6, -33.4) as [number, number]; // Santiago, Chile: UTC-4 with its own summer dates
		await fireEvent.click(frame, { clientX: cx, clientY: cy });
		await fireEvent.click(button(rowOf(l), 'Discard')!);
		const box = (await screen.findByRole('checkbox', { name: 'Change the clock for summer time' })) as HTMLInputElement;
		await fireEvent.click(box); // untick: UTC-4 with no summer time
		await fireEvent.click(box); // tick again: back to the saved zone, never Chile's
		// Nothing is left to save: the row is the saved zone again.
		expect(button(rowOf(l), 'Save')!.disabled).toBe(true);
	});

	it('owner, 2026-11-27 (finding 4): under the tick box, on an hour whose places change on different dates, one line says so', async () => {
		listSettings.mockResolvedValue({ settings: [{ ...TZ, value: 'Africa/Cairo', fromComputer: undefined, zones: [...ZONES, 'Africa/Cairo'] }] });
		render(Page);
		await screen.findByTestId('zone-map-frame');
		expect((await screen.findByTestId('time-zone-mixed-dates')).textContent).toBe(
			'Places on this hour change their clocks on different dates. If yours is wrong, click your own area on the map.'
		);
	});

	it('owner, 2026-11-27 (finding 4): on an hour with one set of summer dates, no such line', async () => {
		listSettings.mockResolvedValue({ settings: [TZ] });
		render(Page);
		await screen.findByTestId('zone-map-frame');
		await screen.findByRole('checkbox', { name: 'Change the clock for summer time' });
		expect(screen.queryByTestId('time-zone-mixed-dates')).toBeNull();
	});

	// Task 191 (owner, 2026-11-27): "a display off what hops server thinks is the current ime in the cucrrent timezone".
	// The row's value says the chosen (unsaved too) zone's time now, on HOPS's clock, moving on at each minute's turn.
	describe("HOPS's time now, in the row's value", () => {
		// 26 Nov 2026, 14:02:10 UTC on HOPS's clock; this browser's clock is 3 minutes behind (never used for the time).
		const NOW = Date.parse('2026-11-26T14:02:10Z');
		beforeEach(() => {
			vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'Date'], shouldAdvanceTime: true });
			vi.setSystemTime(NOW - 180_000);
			noteServerClock(NOW);
		});
		afterEach(() => {
			vi.useRealTimers();
			forgetServerClock();
		});

		it('"UTC+10 · 01:02 now" (Sydney on summer time), moving on at the minute\'s turn, and following the zone chosen', async () => {
			listSettings.mockResolvedValue({ settings: [TZ] });
			render(Page);
			const l = await label();
			await screen.findByTestId('zone-map-frame');
			expect(l.textContent?.trim()).toBe('UTC+10 · 01:02 now');
			// 50 s later on HOPS's clock: 14:03 UTC.
			await vi.advanceTimersByTimeAsync(50_000);
			expect(l.textContent?.trim()).toBe('UTC+10 · 01:03 now');
			// A click on the English Midlands: London's time (unsaved), at once.
			await fireEvent.click(screen.getByTestId('zone-map-frame'), { clientX: MX, clientY: MY });
			expect(l.textContent?.trim()).toBe('UTC · 14:03 now');
			// Not read out at each minute's turn: only when the zone changes.
			expect(l.getAttribute('aria-live')).toBeNull();
		});

		it('the arrow keys: the read-out says the hour chosen and its time now, as pointing at it does', async () => {
			// UTC+1's most common rules stand in Andorra's zone (its first listed place).
			listSettings.mockResolvedValue({ settings: [{ ...TZ, value: 'Europe/London', zones: [...ZONES, 'Europe/Andorra'] }] });
			render(Page);
			const frame = await screen.findByTestId('zone-map-frame');
			await fireEvent.keyDown(frame, { key: 'ArrowRight' });
			// The hour once, then the time (review 1, finding 6): no hour twice, no middle dot.
			expect(screen.getByTestId('time-zone-said').textContent).toBe('Time zone: UTC+1, with summer time. 15:02 there now.');
			expect((await label()).textContent?.trim()).toBe('UTC+1 · 15:02 now');
		});

		it("the arrow keys while HOPS's clock is unknown: the read-out says the hour and its summer time, and no time", async () => {
			forgetServerClock();
			listSettings.mockResolvedValue({ settings: [{ ...TZ, value: 'Europe/London', zones: [...ZONES, 'Europe/Andorra'] }] });
			render(Page);
			const frame = await screen.findByTestId('zone-map-frame');
			await fireEvent.keyDown(frame, { key: 'ArrowRight' });
			expect(screen.getByTestId('time-zone-said').textContent).toBe('Time zone: UTC+1, with summer time');
		});

		it("a zone this browser can't show times for: the row's usual words, no time", async () => {
			listSettings.mockResolvedValue({ settings: [{ ...TZ, value: 'Mars/Olympus_Mons', zones: [...ZONES, 'Mars/Olympus_Mons'] }] });
			render(Page);
			const l = await label();
			await screen.findByTestId('zone-map-frame');
			expect(l.textContent?.trim()).toBe("A time zone this browser can't show times for");
		});

		it('narrow: "· 01:02 now" right beside the drop-down', async () => {
			const width = vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(455);
			try {
				listSettings.mockResolvedValue({ settings: [TZ] });
				render(Page);
				const select = (await screen.findByTestId('zone-map-select')) as HTMLSelectElement;
				const now = screen.getByTestId('time-zone-now');
				expect(now.textContent).toBe('· 01:02 now');
				expect(select.nextElementSibling).toBe(now);
			} finally {
				width.mockRestore();
			}
		});
	});

	it("HOPS's clock unknown (it hasn't said its time yet): the hour alone, never this browser's time", async () => {
		forgetServerClock();
		listSettings.mockResolvedValue({ settings: [TZ] });
		render(Page);
		const l = await label();
		await screen.findByTestId('zone-map-frame');
		expect(l.textContent?.trim()).toBe('UTC+10');
	});

	describe('narrow (owner, 2026-11-27): the drop-down of the hours is the row\'s value', () => {
		let width: ReturnType<typeof vi.spyOn>;
		beforeEach(() => {
			width = vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(455);
		});
		afterEach(() => width.mockRestore());

		it('review 3, finding 1: one "UTC+10" only, the drop-down in the label\'s place; choosing an hour works; the tick box stays', async () => {
			listSettings.mockResolvedValue({ settings: [{ ...TZ, zones: [...ZONES, 'Europe/Andorra'] }] });
			render(Page);
			const select = (await screen.findByTestId('zone-map-select')) as HTMLSelectElement;
			expect(select.id).toBe('setting-time.zone');
			expect(select.closest('.row-control')).toBeTruthy();
			expect(screen.queryByTestId('time-zone-label')).toBeNull();
			// The hour shows once: as the drop-down's choice, with no label beside it saying it again.
			const row = select.closest('[data-setting-row]') as HTMLElement;
			expect([...row.querySelectorAll('p, span')].filter((e) => e.textContent?.trim() === 'UTC+10')).toEqual([]);
			expect(select.selectedOptions[0].textContent).toBe('UTC+10');
			expect(screen.queryByTestId('zone-map-frame')).toBeNull();
			expect(await screen.findByRole('checkbox', { name: 'Change the clock for summer time' })).toBeTruthy();
			const plusOne = [...select.options].find((o) => o.textContent === 'UTC+1')!;
			await fireEvent.change(select, { target: { value: plusOne.value } });
			expect(select.selectedOptions[0].textContent).toBe('UTC+1');
			expect(screen.getByTestId('time-zone-said').textContent).toBe('Time zone: UTC+1, with summer time');
			expect(rowOf(select).classList.contains('dirty')).toBe(true);
		});

		it('review 4, finding 1: the drop-down is named by the row\'s name, as every other drop-down row is (its label)', async () => {
			listSettings.mockResolvedValue({ settings: [TZ] });
			render(Page);
			const select = await screen.findByRole('combobox', { name: 'Time zone' });
			expect(select).toBe(screen.getByTestId('zone-map-select'));
			const label = document.querySelector('label[for="setting-time.zone"]') as HTMLLabelElement;
			expect(label.textContent).toBe('Time zone');
			// The row is still the group its name names.
			expect(screen.getByRole('group', { name: 'Time zone' })).toBeTruthy();
		});

		it('review 3, finding 5: a refused choice puts the drop-down back to the row\'s hour, and says why without naming a map', async () => {
			// Only Australia/Sydney is a zone this HOPS offers here: UTC+1's stand-in isn't.
			listSettings.mockResolvedValue({ settings: [{ ...TZ, zones: ['Australia/Sydney'] }] });
			render(Page);
			const select = (await screen.findByTestId('zone-map-select')) as HTMLSelectElement;
			const plusOne = [...select.options].find((o) => o.textContent === 'UTC+1')!;
			await fireEvent.change(select, { target: { value: plusOne.value } });
			expect(select.selectedOptions[0].textContent).toBe('UTC+10');
			expect(document.body.textContent).toContain("Couldn't choose that time zone: this HOPS doesn't know it. Choose another hour.");
			expect(document.body.textContent).not.toContain('Choose another place');
		});

		it('review 3, finding 2: the mixed-dates line points to a wider window', async () => {
			listSettings.mockResolvedValue({ settings: [{ ...TZ, value: 'Africa/Cairo', fromComputer: undefined, zones: [...ZONES, 'Africa/Cairo'] }] });
			render(Page);
			expect((await screen.findByTestId('time-zone-mixed-dates')).textContent).toBe(
				'Places on this hour change their clocks on different dates. If yours is wrong, set it from a wider window, where you can click your own area on the map.'
			);
		});
	});

	describe('branch review W2: a refusal or a failed Save is said once, in the row, as on every Settings row', () => {
		/** The alerts saying `text` (each one a screen reader reads out). */
		const alertsSaying = (text: string) => [...document.querySelectorAll('[role="alert"]')].filter((e) => e.textContent?.includes(text));
		const once = async (text: string) => {
			await waitFor(() => expect(alertsSaying(text).length).toBeGreaterThan(0));
			const shown = alertsSaying(text);
			expect(shown.length, `alerts saying "${text}"`).toBe(1);
			// In the row's usual error place: under its control, never under the map.
			expect(shown[0].closest('.row-control')).toBeTruthy();
			expect(shown[0].closest('[data-testid="zone-map"]')).toBeNull();
		};
		const SUMMER_REFUSED = "Couldn't change the summer time: this browser or this HOPS doesn't know that time zone.";

		describe('wide (the map)', () => {
			it('a refused tick box', async () => {
				// Unticked, Sydney's hour with no summer time is Australia/Brisbane, which this HOPS doesn't offer here.
				listSettings.mockResolvedValue({ settings: [TZ] });
				render(Page);
				await screen.findByTestId('zone-map-frame');
				await fireEvent.click(await screen.findByRole('checkbox', { name: 'Change the clock for summer time' }));
				await once(SUMMER_REFUSED);
			});

			it('a failed Save', async () => {
				save.mockRejectedValueOnce(new Error('HOPS stopped answering'));
				listSettings.mockResolvedValue({ settings: [TZ] });
				render(Page);
				const l = await label();
				await fireEvent.click(await screen.findByTestId('zone-map-frame'), { clientX: MX, clientY: MY });
				await screen.findByRole('checkbox', { name: 'Change the clock for summer time' });
				await fireEvent.click(button(rowOf(l), 'Save')!);
				await once('HOPS stopped answering');
			});
		});

		describe('narrow (the drop-down)', () => {
			let width: ReturnType<typeof vi.spyOn>;
			beforeEach(() => {
				width = vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(455);
			});
			afterEach(() => width.mockRestore());

			it('a refused drop-down choice', async () => {
				listSettings.mockResolvedValue({ settings: [{ ...TZ, zones: ['Australia/Sydney'] }] });
				render(Page);
				const select = (await screen.findByTestId('zone-map-select')) as HTMLSelectElement;
				await screen.findByRole('checkbox', { name: 'Change the clock for summer time' });
				const plusOne = [...select.options].find((o) => o.textContent === 'UTC+1')!;
				await fireEvent.change(select, { target: { value: plusOne.value } });
				await once("Couldn't choose that time zone: this HOPS doesn't know it. Choose another hour.");
			});

			it('a refused tick box', async () => {
				listSettings.mockResolvedValue({ settings: [TZ] });
				render(Page);
				await screen.findByTestId('zone-map-select');
				await fireEvent.click(await screen.findByRole('checkbox', { name: 'Change the clock for summer time' }));
				await once(SUMMER_REFUSED);
			});

			it('a failed Save', async () => {
				save.mockRejectedValueOnce(new Error('HOPS stopped answering'));
				listSettings.mockResolvedValue({ settings: [{ ...TZ, zones: [...ZONES, 'Europe/Andorra'] }] });
				render(Page);
				const select = (await screen.findByTestId('zone-map-select')) as HTMLSelectElement;
				await screen.findByRole('checkbox', { name: 'Change the clock for summer time' });
				const plusOne = [...select.options].find((o) => o.textContent === 'UTC+1')!;
				await fireEvent.change(select, { target: { value: plusOne.value } });
				await fireEvent.click(button(rowOf(select), 'Save')!);
				await once('HOPS stopped answering');
			});
		});
	});

	it('an hour where every place is of one kind: the tick box shows it, dimmed, with why', async () => {
		listSettings.mockResolvedValue({ settings: [{ ...TZ, value: 'Asia/Kolkata', fromComputer: undefined, zones: [...ZONES, 'Asia/Kolkata'] }] });
		render(Page);
		await screen.findByTestId('zone-map-frame');
		const box = (await screen.findByRole('checkbox', { name: 'Change the clock for summer time' })) as HTMLInputElement;
		expect(box.checked).toBe(false);
		expect(box.disabled).toBe(true);
		expect(screen.getByTestId('time-zone-summer-why').textContent).toBe('No place on UTC+5:30 changes the clock for summer time.');
		expect(box.getAttribute('aria-describedby')).toBe('setting-time.zone-summer-why');
	});

	it('Discard after a pick goes back to the saved zone', async () => {
		listSettings.mockResolvedValue({ settings: [{ ...TZ, value: 'America/New_York', fromComputer: undefined }] });
		render(Page);
		const l = await label();
		await fireEvent.click(await screen.findByTestId('zone-map-frame'), { clientX: MX, clientY: MY });
		expect(l.textContent?.trim()).toMatch(LONDON);
		await fireEvent.click(button(rowOf(l), 'Discard')!);
		expect(l.textContent?.trim()).toMatch(NEW_YORK);
		expect(screen.getByTestId('time-zone-said').textContent).toBe('Time zone: UTC-5, with summer time');
		expect(chosenAreas()).toContain('America/New_York');
		expect(rowOf(l).classList.contains('dirty')).toBe(false);
	});

	it("UTC nobody chose (the computer's zone unreadable): the label shows UTC, the notice says HOPS couldn't read it, and Save is there to keep it", async () => {
		listSettings.mockResolvedValue({ settings: [{ ...TZ, value: 'UTC', default: 'UTC', computerUnread: true, confirmZone: true }] });
		render(Page);
		const l = await label();
		expect(l.textContent?.trim()).toBe('UTC');
		expect(screen.getByTestId('time-zone-from-computer').textContent).toContain(
			"HOPS couldn't read the time zone of the computer it runs on, so it uses UTC. Choose yours, or Save to keep UTC."
		);
		expect(button(rowOf(l), 'Save')!.disabled).toBe(false);
		await fireEvent.click(button(rowOf(l), 'Save')!);
		await waitFor(() => expect(save).toHaveBeenCalledWith('time.zone', 'UTC'));
	});

	it("the computer set to UTC: the label shows UTC, and the notice asks to confirm", async () => {
		listSettings.mockResolvedValue({ settings: [{ ...TZ, value: 'UTC', default: 'UTC', confirmZone: true }] });
		render(Page);
		const l = await label();
		expect(l.textContent?.trim()).toBe('UTC');
		expect(screen.getByTestId('time-zone-from-computer').textContent).toContain('which is set to UTC. Choose yours, or Save to keep UTC.');
		// UTC is no place, but it is an hour: the UTC hour is marked (Task 185, the time zone is the hour).
		await screen.findByTestId('zone-map-frame');
		expect(chosenAreas()).toContain('Africa/Abidjan');
		expect(chosenAreas()).toContain('Europe/London');
		// No line of words under the map (owner, 2026-11-26): the label says the hour.
		expect(screen.queryByTestId('zone-map-status')).toBeNull();
	});

	it("Reset to default follows the computer again: the label shows its zone, Save saves nothing chosen, and \"Taken from the computer\" comes back", async () => {
		const saved = { ...TZ, value: 'America/New_York', fromComputer: undefined };
		listSettings.mockResolvedValueOnce({ settings: [saved] });
		listSettings.mockResolvedValueOnce({ settings: [TZ] }); // HOPS's answer after the save
		render(Page);
		const l = await label();
		expect(screen.queryByTestId('time-zone-from-computer')).toBeNull();
		const row = rowOf(l);
		await fireEvent.click(button(row, 'Reset to default')!);
		expect(l.textContent?.trim()).toMatch(SYDNEY);
		expect(row.classList.contains('dirty')).toBe(true);
		await fireEvent.click(button(row, 'Save')!);
		// Stored as "not set" (the one Reset every setting has), never as a zone or an empty one.
		await waitFor(() => expect(resetSetting).toHaveBeenCalledWith('time.zone'));
		expect(save).not.toHaveBeenCalled();
		expect(await screen.findByTestId('time-zone-from-computer')).toHaveTextContent('Taken from the computer HOPS runs on.');
		expect(l.textContent?.trim()).toMatch(SYDNEY);
		// Nothing saved, the computer's zone in use: nothing left to reset, so the button is dimmed (never removed).
		expect(button(row, 'Reset to default')!.disabled).toBe(true);
	});

	it("a saved zone drawn as part of another's area (Europe/Amsterdam): the label says its hours, the map marks the area it is drawn in", async () => {
		listSettings.mockResolvedValue({ settings: [{ ...TZ, value: 'Europe/Amsterdam', fromComputer: undefined, zones: [...ZONES, 'Europe/Amsterdam', 'Europe/Brussels'] }] });
		render(Page);
		const l = await label();
		await screen.findByTestId('zone-map-frame');
		expect(l.textContent?.trim()).toBe('UTC+1');
		expect(chosenAreas()).toContain('Europe/Brussels');
		// No line of words under the map (owner, 2026-11-26): the label says the hour.
		expect(screen.queryByTestId('zone-map-status')).toBeNull();
		expect(button(rowOf(l), 'Save')!.disabled).toBe(true);
	});

	it('a saved zone this HOPS does not know is said in hours, with the zone in use on the label; no name anywhere on the row', async () => {
		listSettings.mockResolvedValue({ settings: [{ ...TZ, value: 'Europe/London', default: 'Europe/London', chosen: true, unusable: "The saved value can't be used, so HOPS uses its default until you save this setting again. HOPS doesn't know that time zone." }] });
		render(Page);
		const l = await label();
		await screen.findByTestId('zone-map-frame');
		expect(document.body.textContent).toContain("Time zone: the saved time zone isn't one this HOPS knows, so it uses UTC, with summer time.");
		expect(l.textContent?.trim()).toMatch(LONDON);
		const row = l.closest('[data-setting-row]') as HTMLElement;
		expect(`${row.textContent} ${screen.getByTestId('zone-map').textContent}`).not.toMatch(/[A-Z][a-z]+\/[A-Z]|London|Mars/);
	});

	it("the map can't load: the label still shows the saved zone, the map says so with Retry, and Save has nothing to save", async () => {
		loadMap.mockRejectedValueOnce(new Error('HOPS stopped answering'));
		listSettings.mockResolvedValue({ settings: [{ ...TZ, value: 'America/New_York', fromComputer: undefined }] });
		render(Page);
		const l = await label();
		const alert = await screen.findByRole('alert');
		expect(alert.textContent).toContain("Couldn't load the map: HOPS stopped answering. Until it loads, the time zone stays as saved.");
		// The label still says the saved zone's hours (as this browser knows them).
		expect(l.textContent?.trim()).toMatch(NEW_YORK);
		expect(button(rowOf(l), 'Save')!.disabled).toBe(true);
		await fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
		await screen.findByTestId('zone-map-frame');
	});

	it("the map loads only on this page's Time zone row: no row, no map data (the first test checks it loads once with the row)", async () => {
		listSettings.mockResolvedValue({ settings: [LOG] });
		render(Page);
		await screen.findByLabelText(/How much HOPS writes to its log/);
		expect(loadMap).not.toHaveBeenCalled();
	});
});
