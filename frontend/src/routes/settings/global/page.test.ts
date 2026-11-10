import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';

// /settings/global: the global settings, on their own page. The shell only shows a page
// once signed in (with no pending password change), so the page loads its settings when it opens.
vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), replaceState: vi.fn(), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));
vi.mock('$lib/utils/api', async () => ({
	...(await vi.importActual<object>('$lib/utils/api')),
	listSettings: vi.fn(),
	getConfig: vi.fn(() => new Promise(() => {}))
}));
vi.mock('$lib/stores/config', async () => ({
	...(await vi.importActual<object>('$lib/stores/config')),
	saveGlobalSetting: vi.fn(async () => {})
}));

import * as api from '$lib/utils/api';
import { saveGlobalSetting } from '$lib/stores/config';
import { get } from 'svelte/store';
import { replaceState } from '$app/navigation';
import { globalNav, resetGlobalNavForTests } from '$lib/settings/globalNav';
import { globalAnimations } from '$lib/settings/globalAnimations';
import Page from './+page.svelte';
import { guardNavigation, guardUnload, pageUnsaved, resetEditSessionForTests } from '$lib/stores/editSession';
import { confirmModalState, closeConfirmModal } from '$lib/stores/confirmModal';

const listSettings = api.listSettings as unknown as ReturnType<typeof vi.fn>;
const save = saveGlobalSetting as unknown as ReturnType<typeof vi.fn>;

const LOG = { key: 'log.level', value: 'info', default: 'info', type: 'log_level', enum: ['debug', 'info'], description: 'Log level', restartRequired: false };
const PORT = { key: 'server.port', value: '8080', default: '8080', type: 'int', min: 1, max: 65535, description: 'Port', restartRequired: true };

beforeEach(() => {
	vi.clearAllMocks();
	resetGlobalNavForTests();
	listSettings.mockResolvedValue({ settings: [LOG, PORT] });
});

describe('/settings/global', () => {
	it('loads the settings once and shows them grouped', async () => {
		render(Page);
		expect(screen.getByRole('heading', { name: 'Global settings', level: 2 })).toBeTruthy();
		// Log level and port are both in "Server".
		expect(await screen.findByRole('heading', { name: 'Server', level: 3 })).toBeTruthy();
		expect(screen.getAllByRole('heading', { level: 3 })).toHaveLength(1);
		expect(listSettings).toHaveBeenCalledTimes(1);
		expect((screen.getByLabelText(/Log level/) as HTMLSelectElement).value).toBe('info');
	});

	it('every row has the same shape: control, then Reset to default/Discard/Save beside it; boxes fit their values', async () => {
		render(Page);
		const port = (await screen.findByLabelText(/Port/)) as HTMLInputElement;
		for (const el of [port, screen.getByLabelText(/Log level/)]) {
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
		listSettings.mockResolvedValue({ settings: [LOG, PORT], runtime: { container: true } });
		render(Page);
		const note = await screen.findByTestId('container-port-note');
		expect(note.textContent).toMatch(/change the port mapping in your docker-compose\.yml/);
	});

	it('outside a container there is no port-mapping note', async () => {
		render(Page);
		await screen.findByLabelText(/Port/);
		expect(screen.queryByTestId('container-port-note')).toBeNull();
	});

	it('a failed load says so (never an empty page as if there were no settings)', async () => {
		listSettings.mockRejectedValueOnce(new Error('server unreachable'));
		render(Page);
		expect(await screen.findByText(/Failed to load settings: server unreachable/)).toBeTruthy();
		expect(screen.queryByRole('heading', { level: 3 })).toBeNull();
	});

	it('Save writes the draft; a restart-required save raises the restart banner', async () => {
		render(Page);
		const port = (await screen.findByLabelText(/Port/)) as HTMLInputElement;
		await fireEvent.input(port, { target: { value: '9090' } });
		const row = port.closest('.row') as HTMLElement;
		await fireEvent.click(Array.from(row.querySelectorAll('button')).find((b) => b.textContent?.trim() === 'Save')!);
		await waitFor(() => expect(save).toHaveBeenCalled());
		expect(save.mock.calls[0][0]).toBe('server.port');
		expect(String(save.mock.calls[0][1])).toBe('9090');
		expect(await screen.findByText(/need.? a HOPS restart/)).toBeTruthy();
		// Saved: the row is no longer "unsaved" (a number input's value is stored as its text).
		const saveBtn = Array.from(row.querySelectorAll('button')).find((b) => b.textContent?.trim() === 'Save') as HTMLButtonElement;
		await waitFor(() => expect(saveBtn.disabled).toBe(true));
		expect(row.classList.contains('dirty')).toBe(false);
	});

	it('a cleared number is refused on the row ("Enter a number") and never sent', async () => {
		render(Page);
		const port = (await screen.findByLabelText(/Port/)) as HTMLInputElement;
		await fireEvent.input(port, { target: { value: '' } });
		const row = port.closest('.row') as HTMLElement;
		await fireEvent.click(Array.from(row.querySelectorAll('button')).find((b) => b.textContent?.trim() === 'Save')!);
		await waitFor(() => expect(row.textContent).toContain('Enter a number'));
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
	const ICON = { key: 'upload.max_bytes_icon', value: String(10 * MB), default: String(2 * MB), type: 'bytes', min: MB, max: 10 * MB, description: 'Icon uploads bigger than this are refused.', restartRequired: false, adjustedFrom: String(1024 * MB) };

	beforeEach(() => listSettings.mockResolvedValue({ settings: [IMPORT, ICON] }));

	it('labels each limit plainly and shows it in MB, with no "min"', async () => {
		render(Page);
		const imp = (await screen.findByLabelText(/Largest import/)) as HTMLInputElement;
		expect(imp.value).toBe('50');
		expect(screen.getByLabelText(/Largest icon upload/)).toBeTruthy();
		const row = imp.closest('.row') as HTMLElement;
		expect(row.textContent).toContain('MB');
		expect(row.textContent).not.toMatch(/\bmin\b/i);
		expect(row.textContent).not.toContain('52428800');
	});

	it('Save converts MB to bytes', async () => {
		render(Page);
		const imp = (await screen.findByLabelText(/Largest import/)) as HTMLInputElement;
		await fireEvent.input(imp, { target: { value: '75' } });
		const row = imp.closest('.row') as HTMLElement;
		await fireEvent.click(Array.from(row.querySelectorAll('button')).find((b) => b.textContent?.trim() === 'Save')!);
		await waitFor(() => expect(save).toHaveBeenCalledWith('upload.max_bytes_import', String(75 * MB)));
	});

	for (const bad of ['0.5', '', 'abc']) {
		it(`refuses ${JSON.stringify(bad)} with "Must be at least 1 MB" and does not save`, async () => {
			render(Page);
			const imp = (await screen.findByLabelText(/Largest import/)) as HTMLInputElement;
			await fireEvent.input(imp, { target: { value: bad } });
			const row = imp.closest('.row') as HTMLElement;
			await fireEvent.click(Array.from(row.querySelectorAll('button')).find((b) => b.textContent?.trim() === 'Save')!);
			await waitFor(() => expect(row.textContent).toContain('Must be at least 1 MB'));
			expect(save).not.toHaveBeenCalled();
		});
	}

	it('a value clamped on load shows "Lowered from X MB to the new maximum Y MB"', async () => {
		render(Page);
		expect(await screen.findAllByText(/Lowered from 1024 MB to the new maximum 10 MB/)).not.toHaveLength(0);
		const icon = screen.getByLabelText(/Largest icon upload/) as HTMLInputElement;
		expect(icon.value).toBe('10');
		// Saving the setting is how the admin acknowledges it, so Save is available.
		const row = icon.closest('.row') as HTMLElement;
		const saveBtn = Array.from(row.querySelectorAll('button')).find((b) => b.textContent?.trim() === 'Save') as HTMLButtonElement;
		expect(saveBtn.disabled).toBe(false);
		await fireEvent.click(saveBtn);
		await waitFor(() => expect(save).toHaveBeenCalledWith('upload.max_bytes_icon', String(10 * MB)));
		await waitFor(() => expect(screen.queryByText(/Lowered from/)).toBeNull());
	});
});

describe('/settings/global Animations', () => {
	const ANIM = {
		key: 'display.animations', value: 'on', default: 'on', type: 'enum', enum: ['on', 'off', 'always'],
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
			['on', 'On'], ['off', 'Off'], ['always', 'Always']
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

// The settings in logical groups (one table), each a section the sidebar / chips jump to.
describe('/settings/global groups', () => {
	const ANIM = { key: 'display.animations', value: 'off', default: 'on', type: 'enum', enum: ['on', 'off', 'always'], description: 'Animations.', restartRequired: false };
	const IDLE = { key: 'editmode.idle_timeout_minutes', value: '15', default: '15', type: 'duration_minutes', min: 0, max: 1440, description: 'Idle.', restartRequired: false };
	const NEW = { key: 'brand.new_thing', value: '3', default: '3', type: 'int', min: 1, max: 9, description: 'A setting the table does not know yet.', restartRequired: false };

	it('shows the groups in table order as sections with their hash ids; an unknown key is in "Other", last, and editable', async () => {
		listSettings.mockResolvedValue({ settings: [NEW, PORT, IDLE, ANIM, LOG] });
		render(Page);
		await screen.findByRole('heading', { name: 'Other', level: 3 });
		const headings = screen.getAllByRole('heading', { level: 3 });
		expect(headings.map((h) => h.textContent?.trim())).toEqual(['Server', 'Editing', 'Look & motion', 'Other']);
		expect(headings.map((h) => h.closest('section')?.id)).toEqual(['server', 'editing', 'look-motion', 'other']);
		// Within a group, the table's order: port before log level.
		const server = headings[0].closest('section')!;
		expect(Array.from(server.querySelectorAll('.meta-key')).map((c) => c.textContent)).toEqual(['server.port', 'log.level']);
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

	it('has a chip row of the groups (shown on phones); a chip moves to its group', async () => {
		listSettings.mockResolvedValue({ settings: [PORT, ANIM] });
		render(Page);
		const chips = await screen.findByRole('navigation', { name: 'Setting groups' });
		const links = Array.from(chips.querySelectorAll('a'));
		expect(links.map((a) => [a.textContent?.trim(), a.getAttribute('href')])).toEqual([
			['Server', '/settings/global#server'],
			['Look & motion', '/settings/global#look-motion']
		]);
		expect(links[0].getAttribute('aria-current')).toBe('location');
		await fireEvent.click(links[1]);
		expect(get(globalNav).active).toBe('look-motion');
		await waitFor(() => expect(links[1].getAttribute('aria-current')).toBe('location'));
		expect(document.activeElement).toBe(screen.getByRole('heading', { name: 'Look & motion', level: 3 }));
		expect(replaceState).toHaveBeenCalledWith('#look-motion', {});
	});

	it('a failed load lists no groups (never a sidebar of groups with nothing behind them)', async () => {
		listSettings.mockRejectedValueOnce(new Error('down'));
		render(Page);
		await screen.findByText(/Failed to load settings: down/);
		expect(screen.queryByRole('navigation', { name: 'Setting groups' })).toBeNull();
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

	it('a value adjusted on load (Save to acknowledge it) is not an unsaved edit', async () => {
		listSettings.mockResolvedValue({ settings: [LOG, { ...PORT, adjustedFrom: '99999' }] });
		render(Page);
		await portRow();
		await Promise.resolve();
		expect(get(pageUnsaved)).toBe(false);
	});

	it('leaving asks Save / Discard / Stay; Save saves every edited row, then goes on', async () => {
		render(Page);
		const { port } = await portRow();
		await fireEvent.input(port, { target: { value: '9090' } });
		await fireEvent.change(screen.getByLabelText(/Log level/), { target: { value: 'debug' } });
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
	const KEEP = { key: 'backup.keep_days', value: '0', default: '0', type: 'int', max: 3650, description: 'Keep days', restartRequired: false, zeroOff: true };
	const LIFE = { key: 'auth.session_lifetime_hours', value: '24', default: '8760', type: 'duration_hours', min: 1, max: 43800, description: 'Lifetime', restartRequired: false };
	const READ = { key: 'http.read_timeout_seconds', value: '1', default: '60', type: 'duration_seconds', min: 1, max: 3600, description: 'Read', restartRequired: true };
	const RATE = { key: 'auth.login_rate_limit_per_min', value: '20', default: '20', type: 'int', min: 1, max: 1000, description: 'Rate', restartRequired: false };
	const rowOf = (el: HTMLElement) => el.closest('.row') as HTMLElement;
	const saveOf = (row: HTMLElement) => Array.from(row.querySelectorAll('button')).find((b) => b.textContent?.trim() === 'Save') as HTMLButtonElement;

	it('0 shows an unticked box, no amount box, and no "Off" unit choice', async () => {
		listSettings.mockResolvedValue({ settings: [IDLE, EDIT, KEEP] });
		render(Page);
		const idle = (await screen.findByLabelText('Sign out after being idle for')) as HTMLInputElement;
		expect(idle.type).toBe('checkbox');
		expect(idle.checked).toBe(false);
		const row = rowOf(idle);
		expect(row.querySelector('select')).toBeNull();
		expect(row.querySelector('input[type="text"], input[type="number"]')).toBeNull();
		expect(row.textContent).toContain('Default');
		expect(row.textContent).toContain('Off');
		for (const l of ['Edit mode times out after', 'Also keep backups newer than']) {
			expect(((await screen.findByLabelText(l)) as HTMLInputElement).type).toBe('checkbox');
		}
	});

	it('ticking pre-fills the setting\'s default when it has one (15 minutes), else the smallest amount (1)', async () => {
		listSettings.mockResolvedValue({ settings: [IDLE, EDIT, KEEP] });
		render(Page);
		const edit = (await screen.findByLabelText('Edit mode times out after')) as HTMLInputElement;
		await fireEvent.click(edit);
		const editAmount = screen.getByLabelText('Edit mode times out after: amount') as HTMLInputElement;
		expect(editAmount.value).toBe('15');
		expect(rowOf(edit).querySelector('.mb-unit')!.textContent).toBe('minutes');
		const keep = (await screen.findByLabelText('Also keep backups newer than')) as HTMLInputElement;
		await fireEvent.click(keep);
		const keepAmount = screen.getByLabelText('Also keep backups newer than: amount') as HTMLInputElement;
		expect(keepAmount.value).toBe('1');
		expect(rowOf(keep).querySelector('.mb-unit')!.textContent).toBe('day');
		const idle = (await screen.findByLabelText('Sign out after being idle for')) as HTMLInputElement;
		await fireEvent.click(idle);
		// Ruled: ticking idle sign-out offers 1 day (24 hours), not 1 hour.
		expect((screen.getByLabelText('Sign out after being idle for: amount') as HTMLInputElement).value).toBe('1');
		const unit = rowOf(idle).querySelector('select') as HTMLSelectElement;
		expect(Array.from(unit.options).map((o) => o.value)).toEqual(['hours', 'days']);
		expect(unit.value).toBe('days');
		await fireEvent.click(saveOf(rowOf(idle)));
		await waitFor(() => expect(save).toHaveBeenCalledWith('auth.session_idle_hours', '24'));
	});

	it('ticked, an hours-or-days amount saves in hours; unticked saves 0', async () => {
		listSettings.mockResolvedValue({ settings: [{ ...IDLE, value: '48' }] });
		render(Page);
		const idle = (await screen.findByLabelText('Sign out after being idle for')) as HTMLInputElement;
		expect(idle.checked).toBe(true);
		expect((screen.getByLabelText('Sign out after being idle for: amount') as HTMLInputElement).value).toBe('2');
		expect((rowOf(idle).querySelector('select') as HTMLSelectElement).value).toBe('days');
		await fireEvent.click(idle);
		expect(rowOf(idle).classList.contains('dirty')).toBe(true);
		expect(rowOf(idle).querySelector('input[type="text"]')).toBeNull();
		await fireEvent.click(saveOf(rowOf(idle)));
		await waitFor(() => expect(save).toHaveBeenCalledWith('auth.session_idle_hours', '0'));
	});

	it('ticked, 0, empty or too big is refused on the row and never sent', async () => {
		listSettings.mockResolvedValue({ settings: [KEEP] });
		render(Page);
		const keep = (await screen.findByLabelText('Also keep backups newer than')) as HTMLInputElement;
		await fireEvent.click(keep);
		const amount = screen.getByLabelText('Also keep backups newer than: amount') as HTMLInputElement;
		const row = rowOf(keep);
		for (const [v, msg] of [['0', 'at least 1'], ['', 'Enter a number'], ['99999', 'at most 3650']]) {
			await fireEvent.input(amount, { target: { value: v } });
			await fireEvent.click(saveOf(row));
			await waitFor(() => expect(row.textContent).toContain(msg));
		}
		expect(save).not.toHaveBeenCalled();
		await fireEvent.input(amount, { target: { value: '30' } });
		await fireEvent.click(saveOf(row));
		await waitFor(() => expect(save).toHaveBeenCalledWith('backup.keep_days', '30'));
	});

	it('a fixed unit is static text after the box, described by it, and follows the value (1 hour / 24 hours)', async () => {
		listSettings.mockResolvedValue({ settings: [LIFE, READ, RATE] });
		render(Page);
		const life = (await screen.findByLabelText('Stay signed in for')) as HTMLInputElement;
		const unit = rowOf(life).querySelector('.mb-unit') as HTMLElement;
		expect(unit.textContent).toBe('hours');
		expect(life.getAttribute('aria-describedby')).toBe(unit.id);
		expect(unit.previousElementSibling).toBe(life);
		await fireEvent.input(life, { target: { value: '1' } });
		await waitFor(() => expect(unit.textContent).toBe('hour'));
		// The Default / limits line says the unit too.
		expect(rowOf(life).querySelector('.meta-defaults')!.textContent).toContain('Default 8760 hours');
		expect(rowOf(life).querySelector('.meta-defaults')!.textContent).toContain('max 43800 hours');
		const read = (await screen.findByLabelText(/Wait for a whole request/)) as HTMLInputElement;
		expect(rowOf(read).querySelector('.mb-unit')!.textContent).toBe('second');
		// "Failed sign-ins allowed per minute" is a plain count: no unit text, label as it was.
		const rate = (await screen.findByLabelText('Failed sign-ins allowed per minute')) as HTMLInputElement;
		expect(rowOf(rate).querySelector('.mb-unit')).toBeNull();
	});
});
