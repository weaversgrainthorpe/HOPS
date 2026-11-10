import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';

// /settings/helpers: the computers paired with this HOPS, and Add a computer's one-line install.
const api = vi.hoisted(() => ({
	getHelperComputers: vi.fn(),
	getHelperInstallInfo: vi.fn(),
	setHelperAddress: vi.fn(),
	mintHelperCode: vi.fn(),
	renameHelperComputer: vi.fn(),
	removeHelperComputer: vi.fn(),
	getHelperActions: vi.fn(),
	listSettings: vi.fn()
}));
vi.mock('$lib/utils/api', async () => ({
	...(await vi.importActual<object>('$lib/utils/api')),
	...api
}));
const copyText = vi.hoisted(() => vi.fn(async () => {}));
vi.mock('$lib/utils/clipboard', () => ({ copyText }));

import Page from './+page.svelte';
import { globalAnimations } from '$lib/settings/globalAnimations';
import { setAnimationEnv, resetDropAnimationForTests, type AnimationsMode } from '$lib/editor/drag/dropAnimation';
import { SOFT_PULSE_MS, APPEAR_MS, PULSE_RING_GAP_MS } from '$lib/editor/drag/flourishes';
import type { Computer, InstallInfo } from '$lib/helper/computers';

const hour = 3600_000;
const iso = (ms: number) => new Date(ms).toISOString();

function computer(over: Partial<Computer>): Computer {
	return {
		id: 'a1',
		name: 'pgdev',
		account: 'jo',
		os: 'linux',
		arch: 'amd64',
		version: '3.2.0',
		folder: '/home/jo/HOPS actions',
		link: 1,
		lastSeen: iso(Date.now() - 5 * 60_000),
		actionsAt: null,
		createdAt: iso(Date.now() - hour),
		online: true,
		...over
	};
}

function info(over: Partial<InstallInfo> = {}): InstallInfo {
	return {
		hopsVersion: '3.2.0',
		helperAddress: 'http://hops.example.lan:8080',
		downloads: { available: true, version: '3.2.0', files: [] },
		updateKey: '1999.abcd',
		updateKeyExpiresAt: iso(Date.now() + hour),
		...over
	};
}

const lineOf = (p: 'linux' | 'windows') => document.querySelector(`code[data-platform="${p}"]`)?.textContent ?? null;
const row = (name: string) => screen.getByRole('listitem', { name });

beforeEach(() => {
	for (const f of Object.values(api)) f.mockReset();
	copyText.mockClear();
	api.getHelperComputers.mockResolvedValue([
		computer({}),
		computer({ id: 'b2', name: 'winbox', os: 'windows', online: false, lastSeen: iso(Date.now() - 3 * hour) }),
		computer({ id: 'c3', name: 'oldpi', arch: 'armv7', version: '3.1.0' }),
		// A row this page doesn't fully understand: never online.
		{ ...computer({ id: 'd4', name: 'strange' }), online: 'yes' as unknown as boolean }
	]);
	api.getHelperInstallInfo.mockResolvedValue(info());
	api.listSettings.mockRejectedValue(new Error('not asked in these tests'));
	globalAnimations.set(null);
	api.setHelperAddress.mockImplementation(async (a: string) => a.trim().replace(/\/+$/, ''));
	api.mintHelperCode.mockResolvedValue({ code: 'K7Q1-ABCD-EFGH-JKMN', expiresAt: iso(Date.now() + hour) });
});
afterEach(() => vi.restoreAllMocks());

describe('/settings/helpers: computers', () => {
	it('shows each computer online, offline (last seen) or needing an update', async () => {
		render(Page);
		expect(screen.getByRole('heading', { name: 'HOPS helpers', level: 2 })).toBeTruthy();
		await screen.findByText('Offline · last seen 3 hours ago');
		expect(row('pgdev').dataset.state).toBe('online');
		expect(within(row('pgdev')).getByText('Online')).toBeTruthy();
		expect(within(row('pgdev')).queryByText('Update')).toBeNull();
		expect(within(row('pgdev')).getByText('Linux · amd64')).toBeTruthy();
		expect(within(row('pgdev')).getByText('/home/jo/HOPS actions')).toBeTruthy();
		expect(within(row('pgdev')).getByText('jo')).toBeTruthy();

		expect(row('winbox').dataset.state).toBe('offline');
		expect(row('oldpi').dataset.state).toBe('outdated');
		expect(within(row('oldpi')).getByText('Online · its helper is 3.1.0, HOPS is 3.2.0: update it.')).toBeTruthy();
		expect(within(row('oldpi')).getByText('Update')).toBeTruthy();
		// Its update line keeps the pairing: the update key, no code.
		expect(within(row('oldpi')).getByText("if command -v curl >/dev/null; then curl -gsSL 'http://hops.example.lan:8080/api/helpers/install.sh?update=1999.abcd'; else wget -nv --content-on-error -O- 'http://hops.example.lan:8080/api/helpers/install.sh?update=1999.abcd'; fi | sh")).toBeTruthy();
		expect(within(row('winbox')).getByText("& ([scriptblock]::Create((irm 'http://hops.example.lan:8080/api/helpers/install.ps1?update=1999.abcd')))")).toBeTruthy();

		expect(row('strange').dataset.state).toBe('offline');
		expect(within(row('strange')).queryByText('Online')).toBeNull();
	});

	it('a failed load is a visible error, never "no computers"', async () => {
		api.getHelperComputers.mockRejectedValue(new Error('HOPS hit an error'));
		render(Page);
		expect((await screen.findByText(/Couldn't load the computers: HOPS hit an error/)).closest('[role="alert"]')).toBeTruthy();
		expect(screen.queryByText(/No computers yet/)).toBeNull();
	});

	it('says when HOPS has no helper downloads', async () => {
		api.getHelperInstallInfo.mockResolvedValue(info({ downloads: { available: false, problem: 'This HOPS was built without the HOPS helper downloads.', files: [] } }));
		render(Page);
		expect((await screen.findByText(/Lines from this HOPS won't work: This HOPS was built without/)).closest('[role="alert"]')).toBeTruthy();
	});

	it('renames on change, and says so when that fails', async () => {
		api.renameHelperComputer.mockResolvedValueOnce(computer({ name: 'database' }));
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		await fireEvent.change(screen.getByLabelText('Name of pgdev'), { target: { value: ' database ' } });
		await waitFor(() => expect(api.renameHelperComputer).toHaveBeenCalledWith('a1', 'database'));
		await screen.findByLabelText('Name of database');

		api.renameHelperComputer.mockRejectedValueOnce(new Error("A computer's name is 1 to 64 characters."));
		await fireEvent.change(screen.getByLabelText('Name of winbox'), { target: { value: '' } });
		expect(await screen.findByText(/Couldn't rename it: A computer's name is 1 to 64 characters\./)).toBeTruthy();
	});

	it('Remove asks first, showing the uninstall line, then shows it removed with that line', async () => {
		api.removeHelperComputer.mockResolvedValue(undefined);
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		await fireEvent.click(within(row('winbox')).getByRole('button', { name: 'Remove' }));
		const confirm = within(row('winbox')).getByRole('group', { name: 'Remove winbox?' });
		expect(within(confirm).getByText("& 'C:\\Program Files\\HOPS helper\\hops-helper.exe' uninstall")).toBeTruthy();
		expect(api.removeHelperComputer).not.toHaveBeenCalled();
		// Cancel leaves it.
		await fireEvent.click(within(confirm).getByRole('button', { name: 'Cancel' }));
		expect(within(row('winbox')).queryByRole('group', { name: 'Remove winbox?' })).toBeNull();

		await fireEvent.click(within(row('pgdev')).getByRole('button', { name: 'Remove' }));
		const c2 = within(row('pgdev')).getByRole('group', { name: 'Remove pgdev?' });
		expect(within(c2).getByText('sudo /usr/local/bin/hops-helper uninstall')).toBeTruthy();
		await fireEvent.click(within(c2).getByRole('button', { name: "Remove 'pgdev'" }));
		await waitFor(() => expect(row('pgdev').dataset.state).toBe('removed'));
		expect(api.removeHelperComputer).toHaveBeenCalledWith('a1');
		expect(within(row('pgdev')).getByText(/Removed from HOPS/)).toBeTruthy();
		expect(within(row('pgdev')).getByText('sudo /usr/local/bin/hops-helper uninstall')).toBeTruthy();
		expect(within(row('pgdev')).queryByText('Online')).toBeNull();
	});

	describe('refreshes by itself', () => {
		beforeEach(() => vi.useFakeTimers({ shouldAdvanceTime: true }));
		afterEach(() => {
			vi.useRealTimers();
			Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => 'visible' });
		});

		it('a computer that comes online or is just added shows without pressing Refresh', async () => {
			render(Page);
			await screen.findByText('Offline · last seen 3 hours ago');
			api.getHelperComputers.mockResolvedValue([
				computer({}),
				computer({ id: 'b2', name: 'winbox', os: 'windows', online: true, lastSeen: iso(Date.now()) }),
				computer({ id: 'e5', name: 'newbox' })
			]);
			await vi.advanceTimersByTimeAsync(5_000);
			await waitFor(() => expect(row('winbox').dataset.state).toBe('online'));
			expect(row('newbox')).toBeTruthy();
		});

		it('keeps a computer removed here, with its uninstall line, though HOPS no longer lists it', async () => {
			api.removeHelperComputer.mockResolvedValue(undefined);
			render(Page);
			await screen.findByText('Offline · last seen 3 hours ago');
			await fireEvent.click(within(row('pgdev')).getByRole('button', { name: 'Remove' }));
			await fireEvent.click(within(row('pgdev')).getByRole('button', { name: "Remove 'pgdev'" }));
			await waitFor(() => expect(row('pgdev').dataset.state).toBe('removed'));
			api.getHelperComputers.mockResolvedValue([computer({ id: 'b2', name: 'winbox', os: 'windows' })]);
			await vi.advanceTimersByTimeAsync(5_000);
			await waitFor(() => expect(screen.queryByRole('listitem', { name: 'oldpi' })).toBeNull());
			expect(row('pgdev').dataset.state).toBe('removed');
			expect(within(row('pgdev')).getByText('sudo /usr/local/bin/hops-helper uninstall')).toBeTruthy();
		});

		it('a failed refresh says so, keeping the last list', async () => {
			render(Page);
			await screen.findByText('Offline · last seen 3 hours ago');
			api.getHelperComputers.mockRejectedValue(new Error('HOPS is restarting'));
			await vi.advanceTimersByTimeAsync(5_000);
			expect(await screen.findByText(/Couldn't load the computers: HOPS is restarting/)).toBeTruthy();
			expect(row('winbox')).toBeTruthy();
		});

		it('does not ask HOPS while the page is hidden, and asks again when it is seen', async () => {
			render(Page);
			await screen.findByText('Offline · last seen 3 hours ago');
			const calls = api.getHelperComputers.mock.calls.length;
			Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => 'hidden' });
			await vi.advanceTimersByTimeAsync(20_000);
			expect(api.getHelperComputers.mock.calls.length).toBe(calls);
			Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => 'visible' });
			document.dispatchEvent(new Event('visibilitychange'));
			await waitFor(() => expect(api.getHelperComputers.mock.calls.length).toBe(calls + 1));
		});
	});

	// A computer that comes online pulses its dot once; a new one slides in. Never on first load.
	describe('shows what changed', () => {
		let anims: { el: Element; frames: Keyframe[]; opts: KeyframeAnimationOptions }[] = [];
		let reduced = false;
		/** The global Animations setting as HOPS gives it (null: HOPS couldn't be asked). */
		function motion(mode: AnimationsMode | null = 'on') {
			if (mode) api.listSettings.mockResolvedValue({ settings: [{ key: 'display.animations', value: mode }] });
			else api.listSettings.mockRejectedValue(new Error('HOPS is restarting'));
			setAnimationEnv({
				reducedMotion: () => reduced,
				animate: (el, frames, opts) => {
					anims.push({ el, frames, opts });
					return { onfinish: null, oncancel: null, cancel() {} } as unknown as Animation;
				}
			});
		}
		beforeEach(() => {
			vi.useFakeTimers({ shouldAdvanceTime: true });
			resetDropAnimationForTests();
			anims = [];
			reduced = false;
		});
		afterEach(() => {
			vi.useRealTimers();
			resetDropAnimationForTests();
			globalAnimations.set(null);
		});
		const cameOnline = () => api.getHelperComputers.mockResolvedValue([
			computer({}),
			computer({ id: 'b2', name: 'winbox', os: 'windows', online: true, lastSeen: iso(Date.now()) }),
			computer({ id: 'c3', name: 'oldpi', arch: 'armv7', version: '3.1.0' }),
			computer({ id: 'e5', name: 'newbox' })
		]);

		it('reads the global Animations setting itself (no dashboard needed)', async () => {
			motion('always');
			reduced = true;
			render(Page);
			await waitFor(() => expect(api.listSettings).toHaveBeenCalled());
			await screen.findByText('Offline · last seen 3 hours ago');
			cameOnline();
			await vi.advanceTimersByTimeAsync(5_000);
			await waitFor(() => expect(anims.length).toBe(4)); // Always: even under reduced motion (dot, two rings, a slide)
		});

		it('a computer removed and paired again slides in again', async () => {
			motion();
			api.removeHelperComputer.mockResolvedValue(undefined);
			render(Page);
			await screen.findByText('Offline · last seen 3 hours ago');
			await fireEvent.click(within(row('oldpi')).getByRole('button', { name: 'Remove' }));
			await fireEvent.click(within(row('oldpi')).getByRole('button', { name: "Remove 'oldpi'" }));
			await waitFor(() => expect(row('oldpi').dataset.state).toBe('removed'));
			// Gone from HOPS's list, then back: either way it is new to this page.
			api.getHelperComputers.mockResolvedValue([computer({}), computer({ id: 'b2', name: 'winbox', os: 'windows', online: false, lastSeen: iso(Date.now() - 3 * hour) })]);
			await vi.advanceTimersByTimeAsync(5_000);
			await vi.advanceTimersByTimeAsync(0);
			anims = [];
			api.getHelperComputers.mockResolvedValue([
				computer({}), computer({ id: 'b2', name: 'winbox', os: 'windows', online: false, lastSeen: iso(Date.now() - 3 * hour) }),
				computer({ id: 'c3', name: 'oldpi', arch: 'armv7', version: '3.1.0' })
			]);
			await vi.advanceTimersByTimeAsync(5_000);
			await waitFor(() => expect(anims.some((a) => a.el === row('oldpi'))).toBe(true));
		});

		it('removed and paired again before the next refresh: it still slides in', async () => {
			motion();
			api.removeHelperComputer.mockResolvedValue(undefined);
			render(Page);
			await screen.findByText('Offline · last seen 3 hours ago');
			await fireEvent.click(within(row('pgdev')).getByRole('button', { name: 'Remove' }));
			await fireEvent.click(within(row('pgdev')).getByRole('button', { name: "Remove 'pgdev'" }));
			await waitFor(() => expect(row('pgdev').dataset.state).toBe('removed'));
			anims = [];
			await vi.advanceTimersByTimeAsync(5_000); // HOPS still lists it (paired again)
			await waitFor(() => expect(anims.some((a) => a.el === row('pgdev'))).toBe(true));
		});

		it('nothing on first load', async () => {
			motion();
			render(Page);
			await screen.findByText('Offline · last seen 3 hours ago');
			await vi.advanceTimersByTimeAsync(0);
			expect(anims).toEqual([]);
		});

		it('a computer that comes online pulses its dot once; a new one slides in', async () => {
			motion();
			render(Page);
			await screen.findByText('Offline · last seen 3 hours ago');
			cameOnline();
			await vi.advanceTimersByTimeAsync(5_000);
			await waitFor(() => expect(anims.length).toBe(4));
			const dot = row('winbox').querySelector('.dot')!;
			const pulse = anims.find((a) => a.el === dot);
			expect(pulse?.opts.duration).toBe(SOFT_PULSE_MS);
			// Two soft rings spread from the dot, one after the other.
			const rings = anims.filter((a) => a.el.getAttribute('data-testid') === 'flourish-pulse-ring');
			expect(rings.map((a) => a.el.parentElement)).toEqual([dot, dot]);
			expect(rings.map((a) => a.opts.delay)).toEqual([0, PULSE_RING_GAP_MS]);
			expect(rings[0].frames[rings[0].frames.length - 1]).toMatchObject({ opacity: 0 });
			expect(Number(rings[1].opts.delay) + Number(rings[1].opts.duration)).toBeLessThanOrEqual(SOFT_PULSE_MS);
			const slide = anims.find((a) => a.el === row('newbox'));
			expect(slide?.opts.duration).toBe(APPEAR_MS);
			expect(slide?.frames[0]).toMatchObject({ opacity: 0 });
			// Nothing else changed: the next refresh plays nothing.
			anims = [];
			await vi.advanceTimersByTimeAsync(5_000);
			await vi.advanceTimersByTimeAsync(0);
			expect(anims).toEqual([]);
		});

		for (const [why, go] of [['reduced motion', () => { reduced = true; motion('on'); }], ['Animations Off', () => motion('off')], ["the setting couldn't be read", () => motion(null)]] as const) {
			it(`${why}: the list changes, nothing moves`, async () => {
				go();
				render(Page);
				await screen.findByText('Offline · last seen 3 hours ago');
				cameOnline();
				await vi.advanceTimersByTimeAsync(5_000);
				await waitFor(() => expect(row('winbox').dataset.state).toBe('online'));
				expect(row('newbox')).toBeTruthy();
				expect(anims).toEqual([]);
			});
		}
	});

	it('a failed remove says so and keeps the computer', async () => {
		api.removeHelperComputer.mockRejectedValue(new Error("HOPS couldn't remove it. See HOPS's log."));
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		await fireEvent.click(within(row('pgdev')).getByRole('button', { name: 'Remove' }));
		await fireEvent.click(within(row('pgdev')).getByRole('button', { name: "Remove 'pgdev'" }));
		expect(await within(row('pgdev')).findByText(/Couldn't remove it: HOPS couldn't remove it/)).toBeTruthy();
		expect(row('pgdev').dataset.state).toBe('online');
	});

	it('shows its actions and ignored files with their reasons, or the last list with why', async () => {
		api.getHelperActions.mockResolvedValue({
			listing: { folder: '/home/jo/HOPS actions', actions: [{ name: 'Restart Plex', file: 'Restart Plex.sh' }], ignored: [{ file: 'notes.txt', reason: 'not a script this system runs' }] },
			stale: true,
			at: iso(Date.now() - hour),
			problem: "'winbox' is offline. This is the last list HOPS saw."
		});
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		await fireEvent.click(within(row('winbox')).getByRole('button', { name: 'Show its actions' }));
		expect(await within(row('winbox')).findByText('Restart Plex')).toBeTruthy();
		expect(within(row('winbox')).getByText(/not a script this system runs/)).toBeTruthy();
		expect(within(row('winbox')).getByText(/This is the last list HOPS saw/)).toBeTruthy();
	});
});

describe('/settings/helpers: Add a computer', () => {
	it("this browser's line first, Show all for the rest, one hour, Copy", async () => {
		vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue('Mozilla/5.0 (Windows NT 10.0; Win64; x64)');
		render(Page);
		await waitFor(() => expect((screen.getByLabelText('HOPS address for helpers') as HTMLInputElement).value).toBe('http://hops.example.lan:8080'));
		await fireEvent.click(screen.getByRole('button', { name: 'Add a computer' }));
		await waitFor(() => expect(lineOf('windows')).not.toBeNull());
		expect(api.setHelperAddress).not.toHaveBeenCalled(); // already saved
		expect(lineOf('windows')).toBe("& ([scriptblock]::Create((irm 'http://hops.example.lan:8080/api/helpers/install.ps1?code=K7Q1-ABCD-EFGH-JKMN')))");
		expect(lineOf('linux')).toBeNull();
		expect(screen.getByText(/This line works once, for 1 hour/)).toBeTruthy();
		// Windows: run it as the account the scripts run as, an administrator.
		expect(screen.getByText(/on Windows, that account\s+must be an administrator on that computer/)).toBeTruthy();
		expect(
			screen.getByText(
				'In PowerShell on that computer, signed in to the account the scripts should run as. That account must be an administrator on that computer (Windows asks once to allow it):'
			)
		).toBeTruthy();

		await fireEvent.click(screen.getByRole('button', { name: 'Show all' }));
		expect(lineOf('linux')).toBe("if command -v curl >/dev/null; then curl -gsSL 'http://hops.example.lan:8080/api/helpers/install.sh?code=K7Q1-ABCD-EFGH-JKMN'; else wget -nv --content-on-error -O- 'http://hops.example.lan:8080/api/helpers/install.sh?code=K7Q1-ABCD-EFGH-JKMN'; fi | sh");
		const headings = screen.getAllByRole('heading', { level: 4 }).map((h) => h.textContent);
		expect(headings).toEqual(['Windows', 'Linux']);

		const lines = document.querySelectorAll('.lines-panel .line-row');
		await fireEvent.click(within(lines[1] as HTMLElement).getByRole('button', { name: 'Copy' }));
		expect(copyText).toHaveBeenCalledWith("if command -v curl >/dev/null; then curl -gsSL 'http://hops.example.lan:8080/api/helpers/install.sh?code=K7Q1-ABCD-EFGH-JKMN'; else wget -nv --content-on-error -O- 'http://hops.example.lan:8080/api/helpers/install.sh?code=K7Q1-ABCD-EFGH-JKMN'; fi | sh");

		// New line gets a new code.
		api.mintHelperCode.mockResolvedValueOnce({ code: 'ZZZZ-ZZZZ-ZZZZ-ZZZZ', expiresAt: iso(Date.now() + hour) });
		await fireEvent.click(screen.getByRole('button', { name: 'New line' }));
		await waitFor(() => expect(lineOf('windows')).toContain('code=ZZZZ-ZZZZ-ZZZZ-ZZZZ'));
	});

	it('the folder option adds --folder, quoted for the shell', async () => {
		render(Page);
		await waitFor(() => expect(api.getHelperInstallInfo).toHaveBeenCalled());
		await fireEvent.click(screen.getByRole('button', { name: 'Add a computer' }));
		await waitFor(() => expect(lineOf('linux')).not.toBeNull());
		await fireEvent.input(screen.getByLabelText('Actions folder on that computer (optional)'), { target: { value: "/home/jo/my scripts/it's" } });
		expect(lineOf('linux')).toBe(
			`if command -v curl >/dev/null; then curl -gsSL 'http://hops.example.lan:8080/api/helpers/install.sh?code=K7Q1-ABCD-EFGH-JKMN'; else wget -nv --content-on-error -O- 'http://hops.example.lan:8080/api/helpers/install.sh?code=K7Q1-ABCD-EFGH-JKMN'; fi | sh -s -- --folder '/home/jo/my scripts/it'\\''s'`
		);
		await fireEvent.click(screen.getByRole('button', { name: 'Show all' }));
		expect(lineOf('windows')).toBe(
			`& ([scriptblock]::Create((irm 'http://hops.example.lan:8080/api/helpers/install.ps1?code=K7Q1-ABCD-EFGH-JKMN'))) -Folder '/home/jo/my scripts/it''s'`
		);
	});

	it('the address is prefilled with this browser\'s, saved before the first line, and re-renders the lines', async () => {
		api.getHelperInstallInfo.mockResolvedValue(info({ helperAddress: '' }));
		render(Page);
		const field = screen.getByLabelText('HOPS address for helpers') as HTMLInputElement;
		await waitFor(() => expect(field.value).toBe(location.origin));
		expect(screen.getByText(/Not saved yet\./)).toBeTruthy();
		await fireEvent.click(screen.getByRole('button', { name: 'Add a computer' }));
		await waitFor(() => expect(api.setHelperAddress).toHaveBeenCalledWith(location.origin));
		await waitFor(() => expect(lineOf('linux')).toBe(`if command -v curl >/dev/null; then curl -gsSL '${location.origin}/api/helpers/install.sh?code=K7Q1-ABCD-EFGH-JKMN'; else wget -nv --content-on-error -O- '${location.origin}/api/helpers/install.sh?code=K7Q1-ABCD-EFGH-JKMN'; fi | sh`));
		expect(api.setHelperAddress.mock.invocationCallOrder[0]).toBeLessThan(api.mintHelperCode.mock.invocationCallOrder[0]);

		// While typing, the lines keep the saved address (what HOPS's scripts use); saved, they change.
		await fireEvent.input(field, { target: { value: 'http://10.0.0.5:8080/' } });
		expect(lineOf('linux')).toBe(`if command -v curl >/dev/null; then curl -gsSL '${location.origin}/api/helpers/install.sh?code=K7Q1-ABCD-EFGH-JKMN'; else wget -nv --content-on-error -O- '${location.origin}/api/helpers/install.sh?code=K7Q1-ABCD-EFGH-JKMN'; fi | sh`);
		expect(screen.getByText(/Not saved yet: the lines use the saved one/)).toBeTruthy();
		await fireEvent.change(field);
		await waitFor(() => expect(api.setHelperAddress).toHaveBeenLastCalledWith('http://10.0.0.5:8080/'));
		await waitFor(() => expect(lineOf('linux')).toBe("if command -v curl >/dev/null; then curl -gsSL 'http://10.0.0.5:8080/api/helpers/install.sh?code=K7Q1-ABCD-EFGH-JKMN'; else wget -nv --content-on-error -O- 'http://10.0.0.5:8080/api/helpers/install.sh?code=K7Q1-ABCD-EFGH-JKMN'; fi | sh"));
		expect(screen.getByText(/Saved\./)).toBeTruthy();
	});

	it('a new address says the computers still use the old one, and each gets a Move line with a fresh code', async () => {
		render(Page);
		await screen.findByText('Offline · last seen 3 hours ago');
		const field = screen.getByLabelText('HOPS address for helpers') as HTMLInputElement;
		await waitFor(() => expect(field.value).toBe('http://hops.example.lan:8080'));
		expect(screen.queryByText(/Computers already set up still use/)).toBeNull();
		await fireEvent.input(field, { target: { value: 'http://hops.example.lan:9090' } });
		await fireEvent.change(field);
		expect(
			await screen.findByText(/Computers already set up still use http:\/\/hops\.example\.lan:8080\. If HOPS isn't\s+reachable there any more, run each computer's Move line/)
		).toBeTruthy();
		// The update line now uses the new address (the helper refuses it, pointing to the Move line).
		expect(within(row('pgdev')).getByText("if command -v curl >/dev/null; then curl -gsSL 'http://hops.example.lan:9090/api/helpers/install.sh?update=1999.abcd'; else wget -nv --content-on-error -O- 'http://hops.example.lan:9090/api/helpers/install.sh?update=1999.abcd'; fi | sh")).toBeTruthy();

		api.mintHelperCode.mockResolvedValueOnce({ code: 'MOVE-MOVE-MOVE-MOVE', expiresAt: iso(Date.now() + hour) });
		await fireEvent.click(within(row('winbox')).getByRole('button', { name: 'Get a Move line' }));
		const move = await waitFor(() => {
			const el = row('winbox').querySelector('code[data-line="move"]');
			expect(el).not.toBeNull();
			return el!;
		});
		expect(move.textContent).toBe("& ([scriptblock]::Create((irm 'http://hops.example.lan:9090/api/helpers/install.ps1?code=MOVE-MOVE-MOVE-MOVE')))");
		expect(within(row('winbox')).getByText(/This Move line works once, for 1 hour/)).toBeTruthy();
		expect(row('pgdev').querySelector('code[data-line="move"]')).toBeNull();
	});

	it('a refused address says why and gets no line', async () => {
		api.getHelperInstallInfo.mockResolvedValue(info({ helperAddress: '' }));
		api.setHelperAddress.mockRejectedValue(new Error('The HOPS address for helpers must be a full http:// or https:// address'));
		render(Page);
		await waitFor(() => expect((screen.getByLabelText('HOPS address for helpers') as HTMLInputElement).value).not.toBe(''));
		await fireEvent.click(screen.getByRole('button', { name: 'Add a computer' }));
		expect(await screen.findByText(/must be a full http:\/\/ or https:\/\/ address/)).toBeTruthy();
		expect(api.mintHelperCode).not.toHaveBeenCalled();
		expect(lineOf('linux')).toBeNull();
	});

	it('an expired line is shown as expired, and its Copy is off', async () => {
		api.mintHelperCode.mockResolvedValue({ code: 'OLD1-OLD1-OLD1-OLD1', expiresAt: iso(Date.now() - 1000) });
		render(Page);
		await waitFor(() => expect(api.getHelperInstallInfo).toHaveBeenCalled());
		await fireEvent.click(screen.getByRole('button', { name: 'Add a computer' }));
		expect(await screen.findByText(/This line has expired: lines work once, for 1 hour\. Get a new line\./)).toBeTruthy();
		const panel = document.querySelector('.lines-panel') as HTMLElement;
		expect(panel.classList.contains('expired')).toBe(true);
		expect((within(panel).getByRole('button', { name: 'Copy' }) as HTMLButtonElement).disabled).toBe(true);
		expect(screen.queryByText(/This line works once, for 1 hour \(/)).toBeNull();
	});

	it('a failed code is said', async () => {
		api.mintHelperCode.mockRejectedValue(new Error("HOPS couldn't make a pairing code. See HOPS's log."));
		render(Page);
		await waitFor(() => expect(api.getHelperInstallInfo).toHaveBeenCalled());
		await fireEvent.click(screen.getByRole('button', { name: 'Add a computer' }));
		expect(await screen.findByText(/Couldn't get a line: HOPS couldn't make a pairing code/)).toBeTruthy();
	});
});
